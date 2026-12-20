import { spawnSync } from "node:child_process";
import { cp, mkdir, rm, copyFile, chmod } from "node:fs/promises";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const root = dirname(dirname(fileURLToPath(import.meta.url)));
const macos = join(root, "apps/macos");
const platform = `darwin-${process.arch}`;
const staging = join(macos, "resources", platform);
const pnpm = process.env.npm_execpath;
if (!pnpm) throw new Error("Stage macOS resources with pnpm.");

function run(command, args, cwd = root) {
  const result = spawnSync(command, args, { cwd, stdio: "inherit", env: process.env });
  if (result.error) throw result.error;
  if (result.status !== 0) throw new Error(`${command} failed`);
}

await rm(staging, { recursive: true, force: true });
await mkdir(join(staging, "bin"), { recursive: true });

run(process.execPath, [
  pnpm,
  "--filter",
  "@neoread/processor",
  "deploy",
  "--prod",
  "--config.inject-workspace-packages=true",
  "--config.node-linker=hoisted",
  join(staging, "processor"),
]);
await cp(join(root, "apps/processor/dist"), join(staging, "processor"), { recursive: true });

run(process.execPath, [
  pnpm,
  "--filter",
  "@neoread/agent",
  "deploy",
  "--prod",
  "--config.inject-workspace-packages=true",
  "--config.node-linker=hoisted",
  join(staging, "agent"),
]);
await mkdir(join(staging, "agent/dist"), { recursive: true });
await cp(join(root, "apps/agent/dist/main.mjs"), join(staging, "agent/dist/main.mjs"));

await cp(join(root, "apps/web/dist"), join(staging, "web"), { recursive: true });
await cp(join(root, "apps/cite-plugins/wps"), join(staging, "cite-plugins/wps"), {
  recursive: true,
});
await mkdir(join(staging, "cite-plugins/word"), { recursive: true });
await cp(
  join(root, "apps/cite-plugins/word/NeoReadCite.applescript"),
  join(staging, "cite-plugins/word/NeoReadCite.applescript"),
);
await cp(
  join(root, "apps/cite-plugins/word/NeoRead.dotm"),
  join(staging, "cite-plugins/word/NeoRead.dotm"),
).catch(() => {});

for (const name of ["neoread-server", "neoread"]) {
  await copyFile(join(root, "apps/desktop/bin", name), join(staging, "bin", name));
  await chmod(join(staging, "bin", name), 0o755);
}
await copyFile(process.execPath, join(staging, "bin", "node"));
await chmod(join(staging, "bin", "node"), 0o755);
