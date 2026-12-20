import { execFileSync, spawn } from "node:child_process";
import { fileURLToPath } from "node:url";

const root = fileURLToPath(new URL("..", import.meta.url));
const pnpm = process.env.npm_execpath;
if (!pnpm) throw new Error("Start development with pnpm dev:macos");

function run(command, args, cwd = root, env = process.env) {
  execFileSync(command, args, { cwd, stdio: "inherit", env });
}

run(process.execPath, [fileURLToPath(new URL("./prepare-assets.mjs", import.meta.url))]);
run(process.execPath, [pnpm, "--filter", "@neoread/processor", "build"]);
run(process.execPath, [pnpm, "--filter", "@neoread/agent", "build"]);
run(process.execPath, [fileURLToPath(new URL("./build-server.mjs", import.meta.url))]);
run(process.execPath, [pnpm, "--filter", "@neoread/web", "build"], root, {
  ...process.env,
  NODE_OPTIONS: [process.env.NODE_OPTIONS, "--max-old-space-size=8192"].filter(Boolean).join(" "),
});

const macos = fileURLToPath(new URL("../apps/server/cmd/neoread-macos/", import.meta.url));
const child = spawn("go", ["tool", "mygo", "dev"], {
  cwd: macos,
  stdio: "inherit",
  env: { ...process.env, NEOREAD_ROOT: root },
});
child.on("exit", (code) => process.exit(code ?? 1));
for (const signal of ["SIGINT", "SIGTERM"]) {
  process.on(signal, () => child.kill(signal));
}
