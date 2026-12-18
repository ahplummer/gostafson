"""A tiny greeting app."""


def hello(name):
    if not name:
        return "Hello, stranger"
    return "Hello, " + name


def main():
    print(hello("world"))


if __name__ == "__main__":
    main()
