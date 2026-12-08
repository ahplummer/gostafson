package transport

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/ahplummer/gostafson/internal/lineedit"
)

// CLI reads one message per line from an input stream and writes replies to
// an output stream. All messages belong to a single chat. With Color set it
// draws a banner, a colored prompt, a spinner while a turn runs, and colored
// replies.
type CLI struct {
	ChatID string
	Prompt string
	Color  bool
	// Complete returns "/" command and "@" tag candidates for the line
	// editor's hints; main sets it.
	Complete func(word string) []string
	// Status, if set, is shown before the prompt: the chat's sticky profile
	// and attached project ("sonnet · travato ❯").
	Status func() string
	out    io.Writer
	lines  chan lineOrErr
	ed     *lineedit.Editor // set when stdin and stdout are a terminal

	mu   sync.Mutex // guards out and the spinner
	spin *spinner
}

type lineOrErr struct {
	line string
	err  error
}

// NewCLI returns a CLI transport over in and out, without color.
func NewCLI(in io.Reader, out io.Writer) *CLI {
	c := &CLI{ChatID: "cli", Prompt: "> ", out: out, lines: make(chan lineOrErr)}
	go c.read(in)
	return c
}

// NewStdio returns a CLI transport on stdin and stdout, with color when
// stdout is a terminal. When stdin is a terminal too it uses the line
// editor: history, Tab completion, multi-line paste and Ctrl+V images.
func NewStdio() *CLI {
	in, _ := os.Stdin.Stat()
	if !isTerminal(os.Stdout) || in.Mode()&os.ModeCharDevice == 0 {
		return NewCLI(os.Stdin, os.Stdout)
	}
	c := &CLI{ChatID: "cli", Prompt: accent + bold + "❯ " + reset, Color: true, out: os.Stdout}
	keys := make(chan []byte, 16)
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := os.Stdin.Read(buf)
			if n > 0 {
				keys <- append([]byte(nil), buf[:n]...)
			}
			if err != nil {
				close(keys)
				return
			}
		}
	}()
	c.ed = &lineedit.Editor{
		In: keys, Out: os.Stdout, Lock: &c.mu,
		Raw:       func() (func(), error) { return lineedit.MakeRaw(os.Stdin.Fd()) },
		Width:     func() int { return lineedit.Width(os.Stdout.Fd()) },
		Clipboard: lineedit.Clipboard,
		Complete:  func(w string) []string { return c.complete(w) },
	}
	return c
}

func (c *CLI) complete(w string) []string {
	if c.Complete == nil {
		return nil
	}
	return c.Complete(w)
}

func (c *CLI) read(in io.Reader) {
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		c.lines <- lineOrErr{line: sc.Text()}
	}
	err := sc.Err()
	if err == nil {
		err = io.EOF
	}
	c.lines <- lineOrErr{err: err}
	close(c.lines)
}

func (c *CLI) write(s string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	fmt.Fprint(c.out, s)
}

// Banner prints the start-up banner.
func (c *CLI) Banner(version string) {
	c.write(banner(c.Color, version) + "\n")
}

// Note prints a dim informational line.
func (c *CLI) Note(s string) {
	if c.Color {
		s = gray + s + reset
	}
	c.write("  " + s + "\n\n")
}

// Receive prints the prompt and waits for the next non-empty line.
func (c *CLI) Receive(ctx context.Context) (Message, error) {
	if c.ed != nil {
		return c.receiveEdited(ctx)
	}
	for {
		c.write(c.Prompt)
		select {
		case <-ctx.Done():
			return Message{}, ctx.Err()
		case l, ok := <-c.lines:
			if !ok {
				return Message{}, io.EOF
			}
			if l.err != nil {
				c.write("\n")
				return Message{}, l.err
			}
			switch strings.TrimSpace(l.line) {
			case "":
				continue
			case "/exit", "/quit":
				// Ends this terminal session only; other transports never see it.
				return Message{}, io.EOF
			}
			return Message{ChatID: c.ChatID, Sender: "local", Text: l.line}, nil
		}
	}
}

func (c *CLI) receiveEdited(ctx context.Context) (Message, error) {
	for {
		prompt := c.Prompt
		if c.Status != nil {
			if s := c.Status(); s != "" {
				prompt = accent2 + s + reset + " " + c.Prompt
			}
		}
		l, err := c.ed.ReadLine(ctx, prompt, lineedit.Options{History: true, Complete: true})
		if errors.Is(err, lineedit.ErrInterrupt) {
			return Message{}, io.EOF
		}
		if err != nil {
			return Message{}, err
		}
		switch strings.TrimSpace(l.Text) {
		case "":
			if len(l.Images)+len(l.Files) == 0 {
				continue
			}
		case "/exit", "/quit":
			return Message{}, io.EOF
		}
		return Message{ChatID: c.ChatID, Sender: "local", Text: tagFirst(l.Text), Images: l.Images, Files: l.Files}, nil
	}
}

var leadingImages = regexp.MustCompile(`^((?:\[image #\d+\]\s*)+)(@\S+)\s*`)

// tagFirst moves a tag typed right after pasted images to the front, so
// "[image #1] @opus what is this?" goes to @opus: after ⌘V the marker comes
// first, and tags only count at the start of a message.
func tagFirst(text string) string {
	m := leadingImages.FindStringSubmatch(text)
	if m == nil {
		return text
	}
	return m[2] + " " + strings.TrimSpace(m[1]) + " " + text[len(m[0]):]
}

// Send writes text followed by a blank line.
func (c *CLI) Send(_ context.Context, _ string, text string) error {
	if c.Color {
		text = render(text)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err := fmt.Fprintf(c.out, "%s\n\n", text)
	return err
}

// Busy shows a spinner until the returned function is called. Without color
// it does nothing.
func (c *CLI) Busy(_ string) (done func()) {
	if !c.Color {
		return func() {}
	}
	c.mu.Lock()
	c.startSpinLocked()
	c.mu.Unlock()
	return func() {
		c.mu.Lock()
		c.stopSpinLocked()
		c.mu.Unlock()
	}
}

// Progress implements Progresser: a gray line above the spinner. Without
// color it does nothing, so piped output holds only replies.
func (c *CLI) Progress(_ string, text string) {
	if !c.Color {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	// The spinner redraws on its own line at its next tick.
	fmt.Fprintf(c.out, "\r\033[K%s· %s%s\r\n", gray, text, reset)
}

// Ask prints a question and waits for the next line, for approval prompts.
// It works because the CLI handles one message at a time: while a turn runs,
// Receive isn't reading, so the next line is the answer. When ctx ends first
// (the approval timeout) it says so and returns ctx's error. A running
// spinner pauses while the question is open.
func (c *CLI) Ask(ctx context.Context, _ string, question string) (string, error) {
	c.mu.Lock()
	wasSpinning := c.stopSpinLocked()
	if c.ed != nil {
		c.mu.Unlock()
		defer func() {
			if wasSpinning {
				c.mu.Lock()
				c.startSpinLocked()
				c.mu.Unlock()
			}
		}()
		l, err := c.ed.ReadLine(ctx, yellow+bold+"? "+question+reset+" ", lineedit.Options{})
		if err != nil {
			if ctx.Err() != nil {
				c.write("(no answer: treated as no)\n")
			}
			return "", err
		}
		return l.Text, nil
	}
	if c.Color {
		fmt.Fprintf(c.out, "%s? %s%s ", yellow+bold, question, reset)
	} else {
		fmt.Fprintf(c.out, "%s ", question)
	}
	c.mu.Unlock()
	defer func() {
		if wasSpinning {
			c.mu.Lock()
			c.startSpinLocked()
			c.mu.Unlock()
		}
	}()

	select {
	case <-ctx.Done():
		c.write("\n(no answer: treated as no)\n")
		return "", ctx.Err()
	case l, ok := <-c.lines:
		if !ok {
			return "", io.EOF
		}
		if l.err != nil {
			c.write("\n")
			return "", l.err
		}
		return l.line, nil
	}
}

// spinner draws "⠋ Pontificating… 3s" on one line, changing the verb every
// few seconds. All drawing happens under CLI.mu.
type spinner struct {
	stop chan struct{}
	done chan struct{}
}

func (c *CLI) startSpinLocked() {
	if c.spin != nil {
		return
	}
	s := &spinner{stop: make(chan struct{}), done: make(chan struct{})}
	c.spin = s
	go func() {
		defer close(s.done)
		start := time.Now()
		verb := randomVerb("")
		tick := time.NewTicker(90 * time.Millisecond)
		defer tick.Stop()
		for i := 0; ; i++ {
			elapsed := time.Since(start)
			if i > 0 && i%45 == 0 { // about every 4 s
				verb = randomVerb(verb)
			}
			frame := spinFrames[i%len(spinFrames)]
			c.mu.Lock()
			select {
			case <-s.stop:
				c.mu.Unlock()
				return
			default:
			}
			fmt.Fprintf(c.out, "\r\033[K%s%c%s %s%s…%s %s%.0fs%s",
				accent, frame, reset, accent2+italic, verb, reset, gray, elapsed.Seconds(), reset)
			c.mu.Unlock()
			select {
			case <-s.stop:
				return
			case <-tick.C:
			}
		}
	}()
}

// stopSpinLocked stops the spinner and clears its line. It reports whether a
// spinner was running. The caller holds c.mu; the spinner goroutine checks
// stop under the same lock, so it can't draw after this returns.
func (c *CLI) stopSpinLocked() bool {
	s := c.spin
	if s == nil {
		return false
	}
	c.spin = nil
	close(s.stop)
	fmt.Fprint(c.out, "\r\033[K")
	return true
}

// Name implements Transport.
func (c *CLI) Name() string { return "cli" }

// Sequential marks the CLI as handling one message at a time, so Ask can
// read the answer from the same input.
func (c *CLI) Sequential() {}
