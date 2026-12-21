import { spawn, spawnSync } from "node:child_process";
import { existsSync } from "node:fs";
import { copyFile, lstat, readdir, readFile, rm } from "node:fs/promises";
import { homedir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const root = dirname(dirname(fileURLToPath(import.meta.url)));
const config = JSON.parse(await readFile(join(root, "apps/server/cmd/neoread-macos/mygo.json"), "utf8"));
const appName = config.name || "NeoRead";
const app = join(root, `apps/server/cmd/neoread-macos/dist/darwin-${process.arch}/${appName}.app`);
const executable = join(app, "Contents/MacOS", appName);
const resources = join(app, "Contents/Resources");
const processor = join(resources, "processor");
const serverInfo = join(homedir(), `Library/Application Support/${appName}/library/server.json`);

function assert(condition, message) {
  if (!condition) throw new Error(message);
}

assert(existsSync(executable), `缺少打包后的 ${appName}.app`);
assert(existsSync(join(processor, "main.mjs")), "打包后的处理器入口缺失");
assert(!existsSync(join(processor, "dist")), "打包后仍保留重复的 processor/dist");
assert(existsSync(join(processor, "models")), "打包后缺少版面模型");
assert(existsSync(join(processor, "pdfium")), "打包后缺少 PDFium");
assert(existsSync(join(resources, "bin/node")), "打包后缺少内置 Node");
assert(!existsSync(join(resources, "web")), "纯原生 macOS 应用不应在资源目录包含 web 页面");
assert(!existsSync(join(resources, "bin/neoread-server")), "不应再打包独立的 neoread-server");
assert(existsSync(join(resources, "bin/neoread")), "打包后缺少 neoread 命令行");

const onnxRoot = join(processor, "node_modules/onnxruntime-node/bin/napi-v6");
const platforms = await readdir(onnxRoot);
assert(platforms.length === 1 && platforms[0] === "darwin", "ONNX 仍包含其他平台: " + platforms.join(","));
const arches = await readdir(join(onnxRoot, "darwin"));
assert(arches.length === 1 && arches[0] === process.arch, "ONNX 仍包含其他架构: " + arches.join(","));
const nativeDir = join(onnxRoot, "darwin", process.arch);
for (const name of await readdir(nativeDir)) {
  if (/^libonnxruntime\.\d+\.\d+\.\d+\.dylib$/.test(name)) {
    const info = await lstat(join(nativeDir, name));
    assert(info.isSymbolicLink(), "重复的 ONNX 动态库没有去重");
  }
}

const smokeFile = join(processor, "smoke.mjs");
await copyFile(join(root, "scripts/processor-smoke.mjs"), smokeFile);
const smoke = spawnSync(join(resources, "bin/node"), [smokeFile], {
  cwd: processor,
  env: {
    ...process.env,
    NEOREAD_SMOKE_PDF: join(root, "apps/web/public/samples/reading-notes.pdf"),
  },
  encoding: "utf8",
  timeout: 120000,
});
await rm(smokeFile, { force: true });
if (smoke.status !== 0) {
  throw new Error("打包后的处理器无法离线处理 PDF: " + (smoke.stderr || smoke.stdout));
}

async function waitFor(label, check, timeoutMs = 20000) {
  const start = Date.now();
  let last;
  while (Date.now() - start < timeoutMs) {
    try {
      last = await check();
      if (last) return last;
    } catch (error) {
      last = error;
    }
    await new Promise((resolve) => setTimeout(resolve, 250));
  }
  throw new Error(`${label} 超时: ${typeof last === "string" ? last : JSON.stringify(last)}`);
}

async function api(base, token, method, path, body, contentType) {
  const headers = { Authorization: "Bearer " + token };
  if (contentType) headers["Content-Type"] = contentType;
  const response = await fetch(base + path, { method, headers, body });
  const text = await response.text();
  if (!response.ok) throw new Error(`${method} ${path} ${response.status} ${text}`);
  return text ? JSON.parse(text) : null;
}

async function upload(base, token, filename, library) {
  const bytes = await readFile(join(root, "apps/web/public/samples", filename));
  const body = new FormData();
  body.append("file", new Blob([bytes]), filename);
  body.append("library", library);
  const response = await fetch(base + "/api/documents", {
    method: "POST",
    headers: { Authorization: "Bearer " + token },
    body,
  });
  const text = await response.text();
  if (!response.ok) throw new Error(`导入 ${filename} 失败 ${response.status} ${text}`);
  return JSON.parse(text);
}

const child = spawn(executable, [], {
  env: process.env,
  stdio: ["ignore", "pipe", "pipe"],
});
let output = "";
child.stdout.on("data", (chunk) => {
  output += chunk;
});
child.stderr.on("data", (chunk) => {
  output += chunk;
});

try {
  await waitFor("packaged library service", () => existsSync(serverInfo), 60000);
  const info = JSON.parse(await readFile(serverInfo, "utf8"));
  const pdf = await upload(info.url, info.token, "reading-notes.pdf", "papers");
  const bookPdf = await upload(info.url, info.token, "reading-notes.pdf", "books");
  const pdfText = await waitFor("PDF text", async () => {
    const text = await api(info.url, info.token, "GET", `/api/documents/${pdf.id}/text`);
    return text.parsed && text.blocks?.length ? text : null;
  }, 60000);
  const bookPdfText = await waitFor("Book PDF text", async () => {
    const text = await api(info.url, info.token, "GET", `/api/documents/${bookPdf.id}/text`);
    return text.parsed && text.blocks?.length ? text : null;
  }, 60000);
  const pdfSample = pdfText.blocks.map((block) => block.text).join(" ");
  const bookSample = bookPdfText.blocks.map((block) => block.text).join(" ");
  assert(pdfSample.trim(), "打包应用论文 PDF 没有可读文本");
  assert(bookSample.trim(), "打包应用书籍 PDF 没有可读文本");
  console.log(
    JSON.stringify(
      {
        paperPdf: { id: pdf.id, blocks: pdfText.blocks.length, text: pdfSample.slice(0, 80) },
        bookPdf: { id: bookPdf.id, blocks: bookPdfText.blocks.length, text: bookSample.slice(0, 80) },
      },
      null,
      2,
    ),
  );
} catch (error) {
  console.error(output.slice(-4000));
  throw error;
} finally {
  if (child.exitCode === null) {
    child.kill("SIGTERM");
    const stopped = await Promise.race([
      new Promise((resolve) => child.once("exit", () => resolve(true))),
      new Promise((resolve) => setTimeout(() => resolve(false), 3000)),
    ]);
    if (!stopped && child.exitCode === null) child.kill("SIGKILL");
  }
}
