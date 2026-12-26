# Contributing

Thank you for helping. The most useful things are small:

- **Tell us what goes wrong**, in an [issue](https://github.com/Sealos/plotgres/issues): the version, what you did, what happened, and what you expected. Leave out real data, names and passwords. A security hole goes to the [private form](SECURITY.md).
- **Tell us what you miss**, and what you want to find out with it. That helps more than a finished design.
- **Correct a guide** that was wrong or unclear for you.

## Changes to the code

1. For anything larger than a correction, open an issue first and wait for an answer. It would be a pity if your work did not fit.
2. [Development](docs/development.md) says how to run Plotgres, its tests and its checks. `make check` runs most of them. [Words and writing](docs/writing.md) says what things are called, and how texts are written.
3. Read the [decisions](docs/adr) about the part that you change. If you decide something new, write it down there.
4. Add a test that fails without your change, and change the guide if people will notice something.
5. The title of the pull request starts with a type, such as `fix: keep filters after a refresh`. It becomes a line in the changelog, so [write it for the people who read that](docs/development.md#releases).

What we look at above all: Plotgres only reads the databases that people connect, nobody learns of anything that they may not see, and it stays small. A new dependency needs a good reason.

## Licence

Plotgres is under the [Apache License 2.0 with the Commons Clause](LICENSE). What you contribute comes under the same licence, as its section 5 says. Only send what you may give away.
