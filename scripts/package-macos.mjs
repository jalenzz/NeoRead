import { spawnSync } from "node:child_process";
import { readFileSync } from "node:fs";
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
run("go", ["tool", "mygo", "build"], join(root, "apps/server/cmd/neoread-macos"), {
  ...process.env,
  MYGO_LDFLAGS: [process.env.MYGO_LDFLAGS, versionFlags()].filter(Boolean).join(" "),
});

// The app runs the library service in process; it reports the same version
// and commit as the neoread-server sidecar does.
function versionFlags() {
  const version = JSON.parse(readFileSync(join(root, "package.json"), "utf8")).version;
  const commit = spawnSync("git", ["rev-parse", "HEAD"], { cwd: root, encoding: "utf8" }).stdout?.trim() || "";
  return `-X main.neoreadVersion=${version} -X main.buildCommit=${/^[a-f0-9]{40}$/.test(commit) ? commit : "unknown"}`;
}
