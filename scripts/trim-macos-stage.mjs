import { cp, readdir, rm, unlink } from "node:fs/promises";
import { join } from "node:path";
import { dedupeOnnxLibraries } from "./dedupe-onnx.mjs";

export async function flattenProcessorDist(processor) {
  const dist = join(processor, "dist");
  let entries;
  try {
    entries = await readdir(dist);
  } catch (error) {
    if (error && error.code === "ENOENT") return;
    throw error;
  }
  for (const name of entries) {
    await cp(join(dist, name), join(processor, name), { recursive: true });
  }
  await rm(dist, { recursive: true });
}

export async function keepCurrentOnnxRuntime(processor, platform, arch) {
  const nativeRoot = join(processor, "node_modules/onnxruntime-node/bin/napi-v6");
  let platforms;
  try {
    platforms = await readdir(nativeRoot);
  } catch (error) {
    if (error && error.code === "ENOENT") return;
    throw error;
  }
  for (const name of platforms) {
    if (name !== platform) {
      await rm(join(nativeRoot, name), { recursive: true });
      continue;
    }
    for (const candidate of await readdir(join(nativeRoot, name))) {
      if (candidate !== arch)
        await rm(join(nativeRoot, name, candidate), { recursive: true });
    }
  }
}

export async function stripSourceMaps(directory) {
  let entries;
  try {
    entries = await readdir(directory, { withFileTypes: true });
  } catch (error) {
    if (error && error.code === "ENOENT") return 0;
    throw error;
  }
  let removed = 0;
  for (const entry of entries) {
    const path = join(directory, entry.name);
    if (entry.isDirectory()) {
      removed += await stripSourceMaps(path);
      continue;
    }
    if (entry.isFile() && entry.name.endsWith(".map")) {
      await unlink(path);
      removed += 1;
    }
  }
  return removed;
}

export async function trimMacosStage(staging, platform = process.platform, arch = process.arch) {
  const processor = join(staging, "processor");
  await flattenProcessorDist(processor);
  await keepCurrentOnnxRuntime(processor, platform, arch);
  if (platform === "darwin") {
    await dedupeOnnxLibraries(
      join(processor, "node_modules/onnxruntime-node/bin/napi-v6", platform, arch),
    );
  }
  await stripSourceMaps(join(processor, "node_modules"));
  await stripSourceMaps(join(staging, "agent", "node_modules"));
}
