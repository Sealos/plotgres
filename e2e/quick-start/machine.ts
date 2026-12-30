import {
  type ChildProcessByStdio,
  type ChildProcessWithoutNullStreams,
  execFileSync,
  spawn,
  spawnSync,
} from "node:child_process";
import { randomBytes } from "node:crypto";
import { once } from "node:events";
import type { Readable, Writable } from "node:stream";
import { stripVTControlCharacters } from "node:util";

/** What a new machine is. The command keeps it running, and "prepare" makes the user, as root. */
export interface Kind {
  image: string;
  options: string[];
  command: string[];
  prepare: string;
  /** Prints what helps when something fails. */
  logs: string;
}

const user = "ada";
const patience = 5 * 60_000;

/** Has Docker with Compose, and nothing that somebody downloaded or created before. */
export const withDocker: Kind = {
  image: "docker:29-dind",
  options: [],
  // Docker gets only its socket: without a command, the image would also listen on TCP and let everybody in.
  command: ["dockerd", "--host=unix:///var/run/docker.sock"],
  prepare: `
    for _ in $(seq 60); do docker info >/dev/null 2>&1 && break; sleep 1; done
    docker info >/dev/null
    # What the documents ask for, and what people have. util-linux-misc has "script", which makes a terminal.
    apk add --quiet --no-progress bash curl openssl util-linux-misc
    addgroup docker 2>/dev/null || true
    adduser -D -s /bin/bash -G docker ${user}
    chgrp docker /var/run/docker.sock`,
  logs: "for name in $(docker ps --all --format '{{.Names}}'); do echo \"=== $name\"; docker logs --tail 30 $name 2>&1; done",
};

/** A Debian with systemd and a PostgreSQL of its own, without Docker. */
export const withSystemd: Kind = {
  image: "debian:13",
  options: ["--cgroupns=private", "--tmpfs=/run", "--tmpfs=/run/lock"],
  command: [
    "sh",
    "-c",
    `
    export DEBIAN_FRONTEND=noninteractive
    apt-get -qq update && apt-get -qq install --no-install-recommends systemd dbus sudo curl openssl ca-certificates iproute2 procps postgresql >/dev/null &&
      exec /lib/systemd/systemd`,
  ],
  prepare: `
    for _ in $(seq 240); do runuser -u postgres -- pg_isready -q 2>/dev/null && break; sleep 1; done
    runuser -u postgres -- pg_isready
    useradd --create-home --shell /bin/bash ${user}
    echo '${user} ALL=(ALL) NOPASSWD: ALL' >/etc/sudoers.d/${user}`,
  logs: "journalctl --no-pager --lines 60",
};

/**
 * Creates the container $1 with the other parts as its options, image and command, says whether that worked, and removes it when the input ends. That
 * happens however this program ends, also with Ctrl-C, with its terminal or while the container is being created.
 */
const keeper = `
  trap '' PIPE # Nobody may listen any more.
  name=$1
  shift
  docker run --detach --privileged --name "$name" "$@" >/dev/null
  echo $? 2>/dev/null
  read -r _
  # Its own Docker has many files. If they are busy at first, the next attempt succeeds.
  for _ in 1 2 3 4 5; do docker rm --force --volumes "$name" >/dev/null && exit; done
  exit 1`;

/** A new computer: a container with a system of its own, in which an ordinary user follows the documents. */
export class Machine {
  private readonly name: string;
  private readonly keeper: ChildProcessByStdio<Writable, Readable, null>;

  private readonly kind: Kind;

  private constructor(name: string, kind: Kind) {
    this.kind = kind;
    // No other run has this name, so none loses its machine.
    this.name = `${name}-${randomBytes(4).toString("hex")}`;
    // In a session of its own, where the signals of the terminal do not get.
    this.keeper = spawn("sh", ["-c", keeper, "sh", this.name, ...kind.options, kind.image, ...kind.command], {
      detached: true,
      stdio: ["pipe", "pipe", "inherit"],
    });
  }

  static async start(name: string, kind = withDocker): Promise<Machine> {
    const machine = new Machine(name, kind);
    try {
      const [status] = (await once(machine.keeper.stdout, "data")) as [Buffer];
      if (status.toString().trim() !== "0") {
        throw new Error(`${machine.name} could not be created`);
      }
      machine.asRoot(kind.prepare);
      // Whoever reaches its Docker over the network has all rights on the real computer.
      machine.asRoot(`
        if command -v netstat >/dev/null; then listening=$(netstat -ltn); else listening=$(ss -ltnH); fi
        if echo "$listening" | grep LISTEN | grep -vE '(127\\.0\\.0\\.1|\\[?::1\\]?):'; then echo "The new machine listens on the network"; exit 1; fi`);
      return machine;
    } catch (error) {
      await machine.remove();
      throw error;
    }
  }

  async remove() {
    const ended = once(this.keeper, "exit");
    this.keeper.stdin.end();
    const [status] = (await ended) as [number | null];
    if (status !== 0) {
      console.error(`${this.name} could not be removed`);
    }
  }

  /** Runs blocks one after the other in one shell, as somebody who pastes them, and returns what they print. */
  run(folder: string, ...blocks: string[]): string {
    // Each block has to succeed. Its last command decides, as for the person who looks at it.
    const script = blocks.map((block) => `${block}\n__status=$?; [ $__status = 0 ] || exit $__status\n`).join("");
    return this.shell(
      ["--user", user, "--env", `HOME=/home/${user}`, "--workdir", `/home/${user}`],
      "bash",
      `mkdir -p ${folder} && cd ${folder} || exit\n${script}`,
    );
  }

  /** Writes a file, as an editor does. */
  save(folder: string, file: string, content: string) {
    this.run(folder, `cat > ${file} <<'__END__'\n${content}__END__`);
  }

  /** Copies a folder of this computer to the machine. */
  copy(from: string, to: string) {
    execFileSync("docker", ["cp", "--quiet", from, `${this.name}:${to}`]);
  }

  logs(): string {
    return this.asRoot(this.kind.logs);
  }

  asRoot(script: string): string {
    return this.shell([], "sh", `set -e\n${script}`);
  }

  /** Opens a program that needs a terminal. */
  open(command: string): Terminal {
    return new Terminal(
      spawn("docker", [
        "exec",
        "--interactive",
        "--user",
        user,
        "--env",
        `HOME=/home/${user}`,
        "--workdir",
        `/home/${user}`,
        this.name,
        "script",
        "--quiet",
        "--flush",
        "--return",
        "--command",
        command,
        "/dev/null",
      ]),
    );
  }

  private shell(options: string[], program: string, script: string): string {
    // With systemd, a new shell would create files that everybody can write, unlike after a sign-in.
    // Not through the standard input, which a command such as "docker compose exec" would read.
    const { status, stdout, stderr } = spawnSync(
      "docker",
      ["exec", ...options, this.name, program, "-c", `umask 022\n${script}`],
      { encoding: "utf8", maxBuffer: 64 << 20, timeout: patience },
    );
    if (status !== 0) {
      throw new Error(`This failed with status ${String(status)}:\n${script}\n--- It printed:\n${stdout}${stderr}`);
    }
    return stdout;
  }
}

/** What the shell shows when it waits. */
export const prompt = /\$ $/;

/** A terminal in which somebody types and reads. */
export class Terminal {
  private readonly process: ChildProcessWithoutNullStreams;
  private output = "";
  /** Up to where the output was read. */
  private read = 0;

  constructor(process: ChildProcessWithoutNullStreams) {
    this.process = process;
    const add = (data: Buffer) => {
      this.output += data.toString();
    };
    process.stdout.on("data", add);
    process.stderr.on("data", add);
  }

  type(text: string) {
    this.process.stdin.write(`${text}\n`);
  }

  /** Waits until this appears after what was read before, and returns what is there until its end. */
  async see(pattern: RegExp): Promise<string> {
    for (const deadline = Date.now() + patience; ;) {
      // A shell also moves the cursor, which is no text.
      const unread = stripVTControlCharacters(this.output).slice(this.read);
      const found = pattern.exec(unread);
      if (found !== null) {
        const until = found.index + found[0].length;
        this.read += until;
        return unread.slice(0, until);
      }
      if (Date.now() > deadline || this.process.exitCode !== null) {
        throw new Error(`${String(pattern)} does not appear in the terminal:\n${this.output}`);
      }
      await new Promise((resolve) => {
        setTimeout(resolve, 50);
      });
    }
  }

  /** Types a block, answers when it asks for the password, and returns what it prints. */
  async run(block: string, password?: string): Promise<string> {
    this.type(block.trimEnd());
    if (password !== undefined) {
      await this.see(/Password[^:\n]*: ?$/);
      this.type(password);
      // What is typed before the program has the password is lost.
      await this.see(prompt);
    }
    // What is typed is shown too, so it must not look like the answer.
    this.type('echo "status""=$?"');
    const printed = await this.see(/status=\d+/);
    if (!printed.endsWith("status=0")) {
      throw new Error(`This failed in the terminal:\n${block}\n--- It shows:\n${printed}`);
    }
    return printed;
  }

  async leave() {
    this.type("exit");
    if (this.process.exitCode === null) {
      await new Promise((resolve) => {
        this.process.on("exit", resolve);
      });
    }
  }
}
