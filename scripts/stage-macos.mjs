import { spawnSync } from "node:child_process";
import { cp, mkdir, rm, copyFile, chmod, realpath, writeFile } from "node:fs/promises";
import { basename, dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { trimMacosStage } from "./trim-macos-stage.mjs";

const root = dirname(dirname(fileURLToPath(import.meta.url)));
const macos = join(root, "apps/server/cmd/neoread-macos");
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

// The renderer is embedded in the executable from the package's web/ directory.
const embedded = join(macos, "web");
await rm(embedded, { recursive: true, force: true });
await cp(join(root, "apps/web/dist"), embedded, { recursive: true });
await writeFile(join(embedded, ".gitkeep"), "");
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
);

for (const name of ["neoread"]) {
  await copyFile(join(root, "apps/desktop/bin", name), join(staging, "bin", name));
  await chmod(join(staging, "bin", name), 0o755);
}
await bundleNode(await realpath(process.execPath), join(staging, "bin"));
await trimMacosStage(staging);

function dylibs(file) {
  const listed = spawnSync("otool", ["-L", file], { encoding: "utf8" });
  if (listed.status !== 0) throw new Error(`otool failed for ${file}`);
  return listed.stdout
    .split("\n")
    .slice(1)
    .map((line) => line.trim().split(" ")[0])
    .filter(Boolean);
}

async function bundleNode(source, bin) {
  const copied = new Map();
  async function copyLib(path) {
    const name = basename(path);
    if (copied.has(name)) return;
    const dest = join(bin, name);
    copied.set(name, dest);
    await copyFile(path, dest);
    await chmod(dest, 0o755);
    for (const dep of dylibs(path)) {
      if (dep.startsWith("/usr/lib/") || dep.startsWith("/System/")) continue;
      if (dep.startsWith("@rpath/") || dep.startsWith("@loader_path/")) {
        const resolved = join(dirname(path), "..", "lib", basename(dep));
        await copyLib(resolved);
        run("install_name_tool", ["-change", dep, `@loader_path/${basename(dep)}`, dest]);
        continue;
      }
      await copyLib(dep);
      run("install_name_tool", ["-change", dep, `@loader_path/${basename(dep)}`, dest]);
    }
    if (name.endsWith(".dylib"))
      run("install_name_tool", ["-id", `@loader_path/${name}`, dest]);
  }
  await copyLib(source);
  await chmod(join(bin, basename(source)), 0o755);
  if (basename(source) !== "node") {
    await copyFile(join(bin, basename(source)), join(bin, "node"));
    await chmod(join(bin, "node"), 0o755);
  }
  for (const name of copied.keys()) {
    run("codesign", ["--force", "--sign", "-", join(bin, name)]);
  }
  // V8 compiles code as it runs; under the hardened runtime of a signed
  // build Node needs allow-jit. mygo build keeps the entitlements code was
  // signed with, so they are given here, where Node is staged.
  run("codesign", [
    "--force",
    "--sign",
    "-",
    "--entitlements",
    join(macos, "node.entitlements.plist"),
    join(bin, "node"),
  ]);
}
