// Builds Quittance and starts it with the lab on this computer, for somebody who knows neither Go nor PostgreSQL.
// try-quittance.cmd in the root of the repository calls it, and docs/development/try-the-loop.md goes on from there.
//
//   node scripts/lab/try-quittance.mjs [port]
//
// Everything that it writes is in .cache/ and web/dist. The data are in .cache/lab.

import { execFileSync, spawn } from "node:child_process";
import { createWriteStream, existsSync, mkdirSync, openSync, closeSync, readFileSync, writeFileSync } from "node:fs";
import { connect, createServer } from "node:net";
import { join, resolve } from "node:path";
import { createInterface } from "node:readline";

const root = resolve(import.meta.dirname, "../..");
const cache = join(root, ".cache");
const lab = join(cache, "lab");
const windows = process.platform === "win32";
const program = join(lab, "bin", windows ? "quittance.exe" : "quittance");
const domain = "lab.test";

/** Something that the person can do something about. */
class Problem extends Error {}

const say = (text = "") => console.log(text);

// The caches of scripts/env.sh, which a person without Bash cannot source. No setting of another installation of
// Quittance on this computer may reach this one.
const env = Object.fromEntries(Object.entries(process.env).filter(([name]) => !/^QUITTANCE_/i.test(name)));
Object.assign(env, {
  GOMODCACHE: join(cache, "go", "mod"),
  GOCACHE: join(cache, "go", "build"),
  GOTMPDIR: join(cache, "go", "tmp"),
  GOMAXPROCS: env.GOMAXPROCS ?? "6",
  QUITTANCE_PG_CACHE_DIR: join(cache, "embedded-postgres"),
  // Otherwise a pnpm that comes with Node.js asks a question that nobody sees.
  COREPACK_ENABLE_DOWNLOAD_PROMPT: "0",
});

// ---------- what has to be there ----------

/** Runs a command and returns what it says, or undefined if it is not there. Windows starts pnpm only through a shell. */
function ask(command, args) {
  try {
    return execFileSync(command, args, { cwd: join(root, "web"), env, shell: windows, encoding: "utf8", stdio: ["ignore", "pipe", "ignore"] }).trim();
  } catch {
    return undefined;
  }
}

/** Whether a version such as "22.24.0" is at least another one. */
function atLeast(version, least) {
  const [a, b] = [version, least].map((text) => text.split(".").map(Number));
  for (let i = 0; i < b.length; i++) if ((a[i] ?? 0) !== b[i]) return (a[i] ?? 0) > b[i];
  return true;
}

function checkTools() {
  const { packageManager, engines } = JSON.parse(readFileSync(join(root, "web", "package.json"), "utf8"));
  const leastNode = engines.node.replace(">=", "");
  const wantedPnpm = packageManager.replace("pnpm@", "");
  const missing = [];
  if (!atLeast(process.versions.node, leastNode)) {
    missing.push(`Node.js ${process.versions.node} is too old. Install version ${leastNode} or later from https://nodejs.org.`);
  }
  // From 1.21 on Go gets the version that go.mod names by itself.
  const go = /go(\d+\.\d+(\.\d+)?)/.exec(ask("go", ["version"]) ?? "")?.[1];
  if (go === undefined) missing.push("Go is missing. Install it from https://go.dev/dl/.");
  else if (!atLeast(go, "1.21")) missing.push(`Go ${go} is too old. Install the current version from https://go.dev/dl/.`);
  if (ask("pnpm", ["--version"]) === undefined) {
    // Not "npm": Windows PowerShell takes that for npm.ps1, and runs no scripts unless somebody has allowed them.
    const npm = windows ? "npm.cmd" : "npm";
    missing.push(`pnpm is missing. It comes through Node.js. In a terminal, type this and press Enter: ${npm} install --global pnpm@${wantedPnpm}`);
  }
  if (missing.length > 0) {
    throw new Problem([...missing, "Then open a new window and start this again. A window that is open already does not find new programs."].join("\n"));
  }
}

/** Whether a program accepts connections on the port, or keeps others from doing so. */
async function inUse(port) {
  const answers = await new Promise((done) => {
    const socket = connect({ host: "127.0.0.1", port, timeout: 2000 });
    const end = (result) => {
      socket.destroy();
      done(result);
    };
    socket.on("connect", () => end(true)).on("error", () => end(false)).on("timeout", () => end(false));
  });
  if (answers) return true;
  return new Promise((done) => {
    const probe = createServer();
    probe.on("error", () => done(true));
    probe.listen(port, "127.0.0.1", () => probe.close(() => done(false)));
  });
}

/** Windows keeps a program that runs from being written. */
function runsAlready() {
  if (!windows || !existsSync(program)) return false;
  try {
    closeSync(openSync(program, "r+"));
    return false;
  } catch {
    return true;
  }
}

// ---------- building ----------

let interrupted = false;

/** Runs one step of the preparation. What the program writes is of interest only if it fails. */
function step(title, command, args, cwd) {
  process.stdout.write(`  ${title} ... `);
  const begin = Date.now();
  return new Promise((done, fail) => {
    const child = spawn(command, args, { cwd, env, shell: windows, stdio: ["ignore", "pipe", "pipe"] });
    let output = "";
    for (const stream of [child.stdout, child.stderr]) stream.setEncoding("utf8").on("data", (text) => (output += text));
    child.on("error", fail);
    child.on("close", (code) => {
      if (interrupted) return done();
      if (code === 0) {
        say(`${Math.round((Date.now() - begin) / 1000)} s`);
        return done();
      }
      say("failed");
      fail(new Problem(`${output.trim().split("\n").slice(-30).join("\n")}\n\nThis step did not work. The first time it needs a connection to the internet.`));
    });
  });
}

async function prepare() {
  mkdirSync(join(cache, "go", "tmp"), { recursive: true });
  mkdirSync(join(lab, "bin"), { recursive: true });
  // A shell takes the arguments apart at spaces, so paths are quoted for it.
  const path = (text) => (windows ? `"${text}"` : text);
  const web = join(root, "web");
  for (const [title, command, args, cwd] of [
    ["1 of 3  Getting the parts of the web application", "pnpm", ["install", "--frozen-lockfile"], web],
    ["2 of 3  Building the web application", "pnpm", ["run", "build"], web],
    ["3 of 3  Building the server", "go", ["build", "-tags", "dev", "-o", path(program), "./cmd/quittance"], root],
  ]) {
    if (!interrupted) await step(title, command, args, cwd);
  }
}

// ---------- the server ----------

function tellAddress(address, token) {
  say(`
Quittance runs, for this computer only.

  Open in your browser    http://${address}`);
  if (token === undefined) say("  Sign in                 with the email and the password that you chose");
  else say(`  Setup token             ${token}`);
  say(`
  The zone of the lab     ${join(lab, "lab.zone")}
  The test target         ${join(root, "scripts", "lab", "test-target.cmd")}
  The findings file       ${join(root, "scripts", "lab", "findings.jsonl")}

What to do with them is in docs/development/try-the-loop.md.
Leave this window open. Ctrl+C stops everything and keeps your data.`);
}

function serve(port) {
  say("\nStarting the server and its database ...");
  return new Promise((done, fail) => {
    const child = spawn(program, ["dev"], {
      cwd: root,
      env: { ...env, QUITTANCE_LISTEN_ADDR: `127.0.0.1:${port}`, QUITTANCE_DEV_LAB_DOMAIN: domain, QUITTANCE_DEV_DIR: lab },
      stdio: ["ignore", "pipe", "pipe"],
    });
    const log = createWriteStream(join(lab, "server.log"));
    let token;
    let started = false;
    let last = "";
    createInterface({ input: child.stdout }).on("line", (line) => {
      let entry = {};
      try {
        entry = JSON.parse(line);
      } catch {
        // Not a line of the log. It is kept all the same.
      }
      // The token is shown in this window. A file is no place for it.
      token = entry.setup_token ?? token;
      log.write(`${entry.setup_token === undefined ? line : JSON.stringify({ ...entry, setup_token: "[shown in the window]" })}\n`);
      if (entry.msg === "server started") {
        started = true;
        tellAddress(entry.addr, token);
      } else if (entry.level === "ERROR") {
        say(`\nThe server reports an error: ${entry.msg}${entry.error === undefined ? "" : `: ${entry.error}`}`);
      }
    });
    createInterface({ input: child.stderr }).on("line", (line) => {
      last = line;
      log.write(`${line}\n`);
    });
    child.on("error", fail);
    child.on("close", (code) => {
      log.end();
      if (interrupted && code === 0) return done();
      fail(new Problem(`${last}\n\nThe server ${started ? "has stopped by itself" : "did not start"}. Its log is ${join(lab, "server.log")}`));
    });
  });
}

// ---------- from beginning to end ----------

async function main() {
  const port = Number(process.argv[2] ?? 8080);
  if (!Number.isInteger(port) || port < 1 || port > 65535 || process.argv.length > 3) {
    throw new Problem("Use: .\\try-quittance [port]. The port is a number from 1 to 65535, and 8080 without it.");
  }
  if (runsAlready()) throw new Problem("Quittance runs already in another window. Use that one, or stop it there with Ctrl+C first.");
  if (await inUse(port)) {
    const other = port === 8080 ? 8081 : 8080;
    throw new Problem(`Port ${port} is in use by another program. Stop that program, or start Quittance on another port: .\\try-quittance ${other}`);
  }
  checkTools();
  say(`Preparing Quittance. The first time this takes several minutes and gets parts from the internet.\n`);
  await prepare();
  if (!interrupted) await serve(port);
  say("\nStopped. Your data are kept for the next start.");
}

/** Whether this window closes as soon as the program ends, because it was opened by a double click. */
function hasOwnWindow() {
  if (!windows || !process.stdin.isTTY) return false;
  try {
    const query = `$p = Get-CimInstance Win32_Process -Filter 'ProcessId=${process.ppid}'; $p.CommandLine -match ' /c ' -and (Get-Process -Id $p.ParentProcessId).Name -eq 'explorer'`;
    return execFileSync("powershell", ["-NoProfile", "-Command", query], { encoding: "utf8", stdio: ["ignore", "pipe", "ignore"] }).trim() === "True";
  } catch {
    return false;
  }
}

// Ctrl+C reaches every program in this window. The server then stops its database and ends, and this waits for it.
for (const signal of ["SIGINT", "SIGHUP", "SIGTERM"]) {
  process.on(signal, () => {
    if (!interrupted) say("\nStopping ...");
    interrupted = true;
  });
}

main().catch((error) => {
  say(`\n${error instanceof Problem ? error.message : (error.stack ?? String(error))}`);
  process.exitCode = 1;
  if (hasOwnWindow()) createInterface({ input: process.stdin, output: process.stdout }).question("\nPress Enter to close this window. ", () => process.exit());
});
