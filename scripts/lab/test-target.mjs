// The test target of the lab: a small web server on this computer that makes a real mistake, a readable Git configuration,
// and no longer makes it once somebody presses Enter. Quittance does not know this program. It sees only what the web server
// answers.
//
//   node scripts/lab/test-target.mjs
//
// docs/development/try-the-loop.md uses it.

import { createServer } from "node:http";
import { createInterface } from "node:readline";

const port = 8099;
const path = "/.git/config";
// What Git writes into every new repository. It holds no secret.
const file = "[core]\n\trepositoryformatversion = 0\n\tfilemode = false\n\tbare = false\n";

let open = true;

const server = createServer((request, response) => {
  const [asked] = (request.url ?? "/").split("?");
  const found = asked === path ? open : asked === "/";
  response.writeHead(found ? 200 : 404, { "Content-Type": "text/plain; charset=utf-8", "Cache-Control": "no-store" });
  response.end(!found ? "Not found\n" : asked === path ? file : "The test target of the Quittance lab.\n");
});

function tell() {
  console.log(
    open
      ? `\nOPEN    Everybody can read http://127.0.0.1:${port}${path}\n        Press Enter to fix it.`
      : `\nFIXED   http://127.0.0.1:${port}${path} is gone.\n        Press Enter to make the mistake again.`,
  );
}

server.on("error", (error) => {
  console.error(
    error.code === "EADDRINUSE"
      ? `Port ${port} is in use. Is the test target running in another window already? If not, stop the program that uses the port.`
      : `The test target could not start: ${error.message}`,
  );
  process.exitCode = 1;
  // A window that was opened by a double click would close before anybody has read this.
  if (process.stdin.isTTY) createInterface({ input: process.stdin, output: process.stdout }).question("\nPress Enter to close. ", () => process.exit());
});

server.listen(port, "127.0.0.1", () => {
  console.log("The test target of the Quittance lab. Only this computer can reach it. Ctrl+C stops it.");
  tell();
  createInterface({ input: process.stdin }).on("line", () => {
    open = !open;
    tell();
  });
});
