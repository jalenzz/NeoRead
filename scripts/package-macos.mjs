import { spawnSync } from "node:child_process";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const root = dirname(dirname(fileURLToPath(import.meta.url)));
const pnpm = process.env.npm_execpath;
if (!pnpm) throw new Error("Package the macOS app with pnpm.");

function run(command, args, cwd = root, env = process.env) {
  const result = spawnSync(command, args, { cwd, stdio: "inherit", env });
  if (result.error) throw result.error;
  if (result.status !== 0) throw new Error(`${command} failed`);
}

run(process.execPath, [fileURLToPath(new URL("./prepare-assets.mjs", import.meta.url))]);
run(process.execPath, [pnpm, "--filter", "@neoread/processor", "build"]);
run(process.execPath, [pnpm, "--filter", "@neoread/agent", "build"]);
run(process.execPath, [fileURLToPath(new URL("./build-server.mjs", import.meta.url))]);
run(process.execPath, [pnpm, "--filter", "@neoread/web", "build"], root, {
  ...process.env,
  NODE_OPTIONS: [process.env.NODE_OPTIONS, "--max-old-space-size=8192"].filter(Boolean).join(" "),
});
run(process.execPath, [fileURLToPath(new URL("./stage-macos.mjs", import.meta.url))]);
run("go", ["tool", "mygo", "build"], join(root, "apps/macos"));
