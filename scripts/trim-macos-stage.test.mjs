import { mkdir, mkdtemp, readFile, readlink, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { afterEach, expect, test } from "vitest";
import {
  flattenProcessorDist,
  keepCurrentOnnxRuntime,
  stripSourceMaps,
  trimMacosStage,
} from "./trim-macos-stage.mjs";

const directories = [];
afterEach(async () => {
  await Promise.all(directories.splice(0).map((path) => rm(path, { recursive: true, force: true })));
});

async function fixture() {
  const directory = await mkdtemp(join(tmpdir(), "neoread-macos-trim-"));
  directories.push(directory);
  return directory;
}

test("flattens processor dist so models and PDFium stay beside main.mjs", async () => {
  const processor = await fixture();
  await mkdir(join(processor, "dist/models"), { recursive: true });
  await mkdir(join(processor, "dist/pdfium"), { recursive: true });
  await writeFile(join(processor, "dist/main.mjs"), "export {}\n");
  await writeFile(join(processor, "dist/models/layout.onnx"), "model");
  await writeFile(join(processor, "dist/pdfium/libpdfium.dylib"), "pdfium");
  await flattenProcessorDist(processor);
  expect(await readFile(join(processor, "main.mjs"), "utf8")).toBe("export {}\n");
  expect(await readFile(join(processor, "models/layout.onnx"), "utf8")).toBe("model");
  expect(await readFile(join(processor, "pdfium/libpdfium.dylib"), "utf8")).toBe("pdfium");
  await expect(readFile(join(processor, "dist/main.mjs"))).rejects.toMatchObject({ code: "ENOENT" });
});

test("keeps only the current ONNX runtime and drops source maps", async () => {
  const staging = await fixture();
  const native = join(staging, "processor/node_modules/onnxruntime-node/bin/napi-v6");
  await mkdir(join(native, "darwin/arm64"), { recursive: true });
  await mkdir(join(native, "linux/x64"), { recursive: true });
  await mkdir(join(native, "win32/x64"), { recursive: true });
  await writeFile(join(native, "darwin/arm64/onnxruntime_binding.node"), "native");
  await writeFile(join(native, "linux/x64/onnxruntime_binding.node"), "linux");
  await writeFile(join(native, "win32/x64/onnxruntime_binding.node"), "win");
  await mkdir(join(staging, "processor/node_modules/pdfjs-dist"), { recursive: true });
  await writeFile(join(staging, "processor/node_modules/pdfjs-dist/pdf.mjs"), "pdf");
  await writeFile(join(staging, "processor/node_modules/pdfjs-dist/pdf.mjs.map"), "map");
  await mkdir(join(staging, "agent/node_modules/zod"), { recursive: true });
  await writeFile(join(staging, "agent/node_modules/zod/index.js"), "zod");
  await writeFile(join(staging, "agent/node_modules/zod/index.js.map"), "map");
  await keepCurrentOnnxRuntime(join(staging, "processor"), "darwin", "arm64");
  expect(await stripSourceMaps(join(staging, "processor/node_modules"))).toBe(1);
  expect(await stripSourceMaps(join(staging, "agent/node_modules"))).toBe(1);
  expect(await readFile(join(native, "darwin/arm64/onnxruntime_binding.node"), "utf8")).toBe("native");
  await expect(readFile(join(native, "linux/x64/onnxruntime_binding.node"))).rejects.toMatchObject({
    code: "ENOENT",
  });
  await expect(readFile(join(native, "win32/x64/onnxruntime_binding.node"))).rejects.toMatchObject({
    code: "ENOENT",
  });
  expect(await readFile(join(staging, "processor/node_modules/pdfjs-dist/pdf.mjs"), "utf8")).toBe("pdf");
  await expect(
    readFile(join(staging, "processor/node_modules/pdfjs-dist/pdf.mjs.map")),
  ).rejects.toMatchObject({ code: "ENOENT" });
});

test("dedupes identical macOS ONNX libraries after trimming", async () => {
  const staging = await fixture();
  const native = join(staging, "processor/node_modules/onnxruntime-node/bin/napi-v6/darwin/arm64");
  await mkdir(native, { recursive: true });
  await writeFile(join(native, "libonnxruntime.1.dylib"), "onnx");
  await writeFile(join(native, "libonnxruntime.1.30.0.dylib"), "onnx");
  await mkdir(join(staging, "processor/dist"), { recursive: true });
  await writeFile(join(staging, "processor/dist/main.mjs"), "export {}\n");
  await writeFile(join(staging, "processor/dist/models-keep.txt"), "keep");
  await trimMacosStage(staging, "darwin", "arm64");
  expect(await readlink(join(native, "libonnxruntime.1.30.0.dylib"))).toBe("libonnxruntime.1.dylib");
  expect(await readFile(join(staging, "processor/main.mjs"), "utf8")).toBe("export {}\n");
  expect(await readFile(join(staging, "processor/models-keep.txt"), "utf8")).toBe("keep");
});
