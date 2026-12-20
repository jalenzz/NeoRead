import { execFileSync } from "node:child_process";
import { fileURLToPath } from "node:url";

const root = fileURLToPath(new URL("..", import.meta.url));
const pnpm = process.env.npm_execpath;
if (!pnpm) throw new Error("Build the hosted frontend with pnpm");

execFileSync(process.execPath, [fileURLToPath(new URL("./prepare-assets.mjs", import.meta.url))], {
  cwd: root,
  stdio: "inherit",
});
execFileSync(process.execPath, [pnpm, "--filter", "@neoread/web", "build"], {
  cwd: root,
  stdio: "inherit",
});
