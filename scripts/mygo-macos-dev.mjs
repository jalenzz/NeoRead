import { spawn, execFileSync } from "node:child_process";
import { fileURLToPath } from "node:url";

const root = fileURLToPath(new URL("..", import.meta.url));
const pnpm = process.env.npm_execpath;
if (!pnpm) throw new Error("Start the macOS shell with pnpm or mygo from the repo");

execFileSync(process.execPath, [fileURLToPath(new URL("./prepare-assets.mjs", import.meta.url))], {
  cwd: root,
  stdio: "inherit",
});

const web = spawn(process.execPath, [pnpm, "--filter", "@neoread/web", "dev"], {
  cwd: root,
  stdio: "inherit",
});
web.on("exit", (code) => process.exit(code ?? 1));
for (const signal of ["SIGINT", "SIGTERM"]) {
  process.on(signal, () => web.kill("SIGTERM"));
}
