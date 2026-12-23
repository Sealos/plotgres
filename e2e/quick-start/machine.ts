import { type ChildProcessWithoutNullStreams, spawn, spawnSync } from "node:child_process";
import { stripVTControlCharacters } from "node:util";

/** Has Docker with Compose, and nothing that somebody downloaded or created before. */
const image = "docker:29-dind";
const user = "ada";
const patience = 5 * 60_000;

function docker(...parts: string[]) {
  const { status, stdout, stderr } = spawnSync("docker", parts, { encoding: "utf8", maxBuffer: 64 << 20 });
  if (status !== 0) {
    throw new Error(`docker ${parts.join(" ")}\n${stdout}${stderr}`);
  }
  return stdout;
}

/** A new computer: a container with a Docker of its own, in which an ordinary user follows the documents. */
export class Machine {
  private readonly name: string;

  constructor(name: string) {
    this.name = name;
    this.remove(); // One that a run before left behind, because it was killed.
    docker("run", "--detach", "--privileged", "--name", name, "--env", "DOCKER_TLS_CERTDIR=", image);
    try {
      this.asRoot(`
        for _ in $(seq 60); do docker info >/dev/null 2>&1 && break; sleep 1; done
        docker info >/dev/null
        # What the documents ask for, and what people have. util-linux-misc has "script", which makes a terminal.
        apk add --quiet --no-progress bash curl openssl util-linux-misc
        addgroup docker 2>/dev/null || true
        adduser -D -s /bin/bash -G docker ${user}
        chgrp docker /var/run/docker.sock`);
    } catch (error) {
      this.remove();
      throw error;
    }
  }

  remove() {
    // Its own Docker has many files. If they are busy at first, the next attempt succeeds.
    for (let attempt = 1; attempt <= 5; attempt++) {
      const { status, stderr } = spawnSync("docker", ["rm", "--force", "--volumes", this.name], { encoding: "utf8" });
      if (status === 0) {
        return;
      }
      console.error(`${this.name} could not be removed: ${stderr.trim()}`);
    }
  }

  /** Runs blocks one after the other in one shell, as somebody who pastes them, and returns what they print. */
  run(folder: string, ...blocks: string[]): string {
    // Each block has to succeed. Its last command decides, as for the person who looks at it.
    const script = blocks.map((block) => `${block}\n__status=$?; [ $__status = 0 ] || exit $__status\n`).join("");
    return this.shell(["--user", user, "--env", `HOME=/home/${user}`, "--workdir", `/home/${user}`], "bash", `mkdir -p ${folder} && cd ${folder} || exit\n${script}`);
  }

  /** Writes a file, as an editor does. */
  save(folder: string, file: string, content: string) {
    this.run(folder, `cat > ${file} <<'__END__'\n${content}__END__`);
  }

  asRoot(script: string): string {
    return this.shell([], "sh", `set -e\n${script}`);
  }

  /** Opens a program that needs a terminal. */
  open(command: string): Terminal {
    return new Terminal(spawn("docker", ["exec", "--interactive", "--user", user, "--env", `HOME=/home/${user}`, "--workdir", `/home/${user}`, this.name,
      "script", "--quiet", "--flush", "--return", "--command", command, "/dev/null"]));
  }

  private shell(options: string[], program: string, script: string): string {
    // Not through the standard input, which a command such as "docker compose exec" would read.
    const { status, stdout, stderr } = spawnSync("docker", ["exec", ...options, this.name, program, "-c", script], { encoding: "utf8", maxBuffer: 64 << 20, timeout: patience });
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
    const add = (data: Buffer) => { this.output += data.toString(); };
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
      await new Promise((resolve) => { setTimeout(resolve, 50); });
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
      await new Promise((resolve) => { this.process.on("exit", resolve); });
    }
  }
}
