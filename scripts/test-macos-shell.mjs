import { spawn } from "node:child_process";
import { existsSync } from "node:fs";
import { rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const root = dirname(dirname(fileURLToPath(import.meta.url)));
const macos = join(root, "apps/macos");
const socket = join(tmpdir(), `neoread-macos-test-${process.pid}.sock`);
const required = [
  join(root, "apps/desktop/bin/neoread-server"),
  join(root, "apps/web/dist/index.html"),
  join(root, "apps/agent/dist/main.mjs"),
  join(root, "apps/processor/dist/main.mjs"),
  join(root, "apps/web/dist/samples/the-art-of-reading.epub"),
];
for (const path of required) {
  if (!existsSync(path)) throw new Error(`缺少 ${path}，请先构建开发产物`);
}

function run(command, args, options = {}) {
  return new Promise((resolve, reject) => {
    const child = spawn(command, args, { stdio: ["ignore", "pipe", "pipe"], ...options });
    let stdout = "";
    let stderr = "";
    child.stdout.on("data", (chunk) => {
      stdout += chunk;
    });
    child.stderr.on("data", (chunk) => {
      stderr += chunk;
    });
    child.on("error", reject);
    child.on("exit", (code) => {
      if (code === 0) resolve(stdout.trim());
      else reject(new Error(`${command} ${args.join(" ")} failed: ${stderr || stdout}`));
    });
  });
}

async function automation(args) {
  return run("mygo-automation", args, {
    env: { ...process.env, MYGO_AUTOMATION: socket },
  });
}

async function evaluate(script) {
  const raw = await automation(["eval", script]);
  try {
    return JSON.parse(raw);
  } catch {
    return raw;
  }
}

async function waitFor(label, check, timeoutMs = 20000) {
  const start = Date.now();
  let last;
  while (Date.now() - start < timeoutMs) {
    try {
      last = await check();
      if (last && !last.waiting) return last;
    } catch (error) {
      last = error;
    }
    await new Promise((resolve) => setTimeout(resolve, 250));
  }
  throw new Error(`${label} 超时: ${typeof last === "string" ? last : JSON.stringify(last)}`);
}

const child = spawn("go", ["tool", "mygo", "dev"], {
  cwd: macos,
  env: {
    ...process.env,
    NEOREAD_ROOT: root,
    MYGO_AUTOMATION: socket,
    PATH: `${process.env.HOME}/go/bin:${process.env.PATH}`,
  },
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
  await waitFor("automation socket", () => existsSync(socket), 60000);
  await automation(["open", "--socket", socket]);
  const hosted = await waitFor("reader window", async () => {
    const page = await evaluate(
      `JSON.stringify({href: location.href, desktop: !!window.neoreadDesktop, apiBase: window.neoreadHost?.apiBase || "", hasToken: !!window.neoreadHost?.token, text: document.body.innerText.slice(0, 80)})`,
    );
    return page.desktop && page.href.startsWith("mygo://localhost/") && page.apiBase.startsWith("http://127.0.0.1:") && page.hasToken
      ? page
      : null;
  }, 60000);

  await evaluate(`
    (() => {
      const clickText = (text) => {
        const node = [...document.querySelectorAll("button, label")].find((n) => (n.textContent || "").includes(text));
        if (node) node.click();
      };
      clickText("中文");
      clickText("继续");
      clickText("跳过引导");
      clickText("我是老用户");
      const close = [...document.querySelectorAll("button")].find((n) => (n.getAttribute("aria-label") || "") === "Close");
      if (close) close.click();
      return true;
    })()
  `);

  const library = await evaluate(`window.neoreadDesktop.libraryLocation()`);
  if (!library) throw new Error("书库位置为空");

  const desktop = await evaluate(`
    (async () => {
      const proxy = await window.neoreadDesktop.proxySettings();
      const command = await window.neoreadDesktop.commandLine();
      const links = await window.mygo.call("Desktop.TakeLinks");
      const plugins = await window.neoreadDesktop.citePlugins();
      const known = await window.neoreadDesktop.chatFilesKnown(["local-00000000"]);
      await window.neoreadDesktop.setDocumentTabActive(true);
      const tabAccel = await window.mygo.call("Desktop.CloseMenuAccelerator");
      await window.neoreadDesktop.setDocumentTabActive(false);
      const libraryAccel = await window.mygo.call("Desktop.CloseMenuAccelerator");
      const picked = new File(["%PDF"], "picked.pdf", { type: "application/pdf" });
      const transfer = new DataTransfer();
      transfer.items.add(picked);
      document.dispatchEvent(new DragEvent("drop", { bubbles: true, dataTransfer: transfer }));
      const pickedHasPath = window.neoreadDesktop.chatFileHasPath(picked);
      await window.neoreadDesktop.rememberChatFile(["local-a1b2c3d4"], picked);
      const pickedKnown = await window.neoreadDesktop.chatFilesKnown(["local-a1b2c3d4"]);
      window.neoreadDesktop.recordDiagnostic({event: "desktop.shell_test", detail: "live"});
      return JSON.stringify({
        proxyMode: proxy && proxy.settings && proxy.settings.mode,
        commandSupported: !!(command && command.supported),
        links: Array.isArray(links) ? links.length : -1,
        wordPlugin: Array.isArray(plugins) && plugins.some((item) => item.kind === "word"),
        chatUnknown: Array.isArray(known) && known[0] === false,
        tabAccel,
        libraryAccel,
        pickedHasPath,
        pickedKnown: Array.isArray(pickedKnown) && pickedKnown[0] === true,
        keys: [
          "proxySettings",
          "saveProxySettings",
          "checkProxy",
          "commandLine",
          "setCommandLine",
          "exportDiagnostics",
          "onOpenLink",
          "restart",
          "citePlugins",
          "findEndNoteLibraries",
          "chatFilesKnown",
          "openPaperAttachment",
          "chooseChatWorkDirectory",
          "chooseZoteroDirectory",
          "setDocumentTabActive",
          "checkForUpdates",
        ].every((key) => typeof window.neoreadDesktop[key] === "function"),
      });
    })()
  `);
  if (!desktop.keys || !desktop.proxyMode || desktop.commandSupported || desktop.links < 0 || !desktop.wordPlugin || !desktop.chatUnknown) {
    throw new Error("桌面能力未接到页面: " + JSON.stringify(desktop));
  }
  if (desktop.tabAccel !== "" || desktop.libraryAccel !== "CmdOrCtrl+W") {
    throw new Error("文档标签未接管关闭快捷键: " + JSON.stringify(desktop));
  }
  if (!desktop.pickedHasPath || !desktop.pickedKnown) {
    throw new Error("无 path 的聊天附件未能记住: " + JSON.stringify(desktop));
  }

  const pdf = await waitFor("PDF canvas", async () => {
    return evaluate(`
      (async () => {
        const canvasNow = document.querySelector("canvas");
        const layerNow = document.querySelector(".textLayer");
        if (canvasNow && layerNow && layerNow.textContent.trim()) {
          return JSON.stringify({width: canvasNow.width, height: canvasNow.height, text: layerNow.textContent.trim().slice(0, 80)});
        }
        const pdfTab = [...document.querySelectorAll("button, [role=tab]")].find((n) => (n.textContent || "").includes("Attention Is All You Need"));
        if (pdfTab) pdfTab.click();
        const title = document.querySelector(".paper-row-title-text");
        if (title) title.click();
        await new Promise((resolve) => setTimeout(resolve, 300));
        const start = [...document.querySelectorAll("button")].find((n) => (n.textContent || "").trim() === "开始阅读" || (n.textContent || "").includes("继续阅读"));
        if (start) start.click();
        await new Promise((resolve) => setTimeout(resolve, 800));
        const canvas = document.querySelector("canvas");
        const layer = document.querySelector(".textLayer");
        if (canvas && layer && layer.textContent.trim()) {
          return JSON.stringify({width: canvas.width, height: canvas.height, text: layer.textContent.trim().slice(0, 80)});
        }
        return JSON.stringify({waiting: true, text: document.body.innerText.slice(0, 160)});
      })()
    `);
  }, 30000);
  if (!(pdf.width > 0 && pdf.height > 0 && pdf.text)) {
    throw new Error("PDF 未渲染出页面和文本层: " + JSON.stringify(pdf));
  }

  const crossOrigin = await evaluate(`
    (async () => {
      const base = window.neoreadHost?.apiBase || "";
      const token = window.neoreadHost?.token || sessionStorage.getItem("neoread-session");
      const docsRes = await fetch(base + "/api/documents", {
        headers: { Authorization: "Bearer " + token },
      });
      if (!docsRes.ok) throw new Error("读取文档列表失败 " + docsRes.status);
      const docs = await docsRes.json();
      const paper = docs.find((item) => item.type === "pdf");
      if (!paper) throw new Error("未找到用于跨源测试的 PDF 论文");

      // 1) Cross-origin XMLHttpRequest attachment upload, download, and cleanup.
      const payloadText = "neoread-xhr-shell-test-" + Date.now();
      const uploadFile = new File([payloadText], "shell-test-attachment.txt", { type: "text/plain" });
      const uploaded = await new Promise((resolve, reject) => {
        const xhr = new XMLHttpRequest();
        xhr.open("POST", base + "/api/documents/" + encodeURIComponent(paper.id) + "/attachments");
        xhr.setRequestHeader("Authorization", "Bearer " + token);
        xhr.onload = () => {
          if (xhr.status < 200 || xhr.status >= 300) {
            reject(new Error("XHR 附件上传失败 " + xhr.status + " " + xhr.responseText));
            return;
          }
          try {
            resolve(JSON.parse(xhr.responseText));
          } catch {
            reject(new Error("XHR 附件响应解析失败"));
          }
        };
        xhr.onerror = () => reject(new Error("XHR 附件上传连接中断"));
        const form = new FormData();
        form.append("file", uploadFile);
        xhr.send(form);
      });
      if (!uploaded?.id) throw new Error("XHR 附件上传未返回 id");
      const attachmentPath =
        base +
        "/api/documents/" +
        encodeURIComponent(paper.id) +
        "/attachments/" +
        encodeURIComponent(uploaded.id);
      let downloadedText = "";
      try {
        const fileRes = await fetch(attachmentPath + "/file", {
          headers: { Authorization: "Bearer " + token },
        });
        if (!fileRes.ok) throw new Error("读取跨源附件失败 " + fileRes.status);
        downloadedText = await fileRes.text();
      } finally {
        const removed = await fetch(attachmentPath, {
          method: "DELETE",
          headers: { Authorization: "Bearer " + token },
        });
        if (!removed.ok) throw new Error("清理跨源附件失败 " + removed.status);
      }

      // 2) Cross-origin /pub/ image decode under the hosted page's CSP.
      const coverUrl =
        base +
        "/pub/" +
        encodeURIComponent(token) +
        "/" +
        encodeURIComponent(paper.id) +
        "/neoread-cover";
      const existingCover = await fetch(coverUrl);
      if (!existingCover.ok) {
        const canvas = document.querySelector("canvas");
        if (!canvas) throw new Error("缺少已渲染的 PDF canvas 用于生成封面");
        const jpeg = await new Promise((resolve, reject) =>
          canvas.toBlob(
            (blob) => (blob ? resolve(blob) : reject(new Error("生成封面 JPEG 失败"))),
            "image/jpeg",
            0.8,
          ),
        );
        const saved = await fetch(base + "/api/documents/" + encodeURIComponent(paper.id) + "/cover", {
          method: "PUT",
          headers: {
            Authorization: "Bearer " + token,
            "Content-Type": "image/jpeg",
          },
          body: jpeg,
        });
        if (!saved.ok) throw new Error("上传 PDF 封面失败 " + saved.status);
      }
      const coverSrc = coverUrl + "?v=" + Date.now();
      const image = await new Promise((resolve, reject) => {
        const img = document.createElement("img");
        img.style.cssText = "position:fixed;left:-9999px;top:0;";
        const cleanup = () => img.remove();
        img.onload = () => {
          const result = {
            src: img.src,
            complete: img.complete,
            naturalWidth: img.naturalWidth,
            naturalHeight: img.naturalHeight,
          };
          cleanup();
          resolve(result);
        };
        img.onerror = () => {
          cleanup();
          reject(new Error("跨源 /pub/ 封面图片加载失败: " + coverSrc));
        };
        document.body.appendChild(img);
        img.src = coverSrc;
      });

      return JSON.stringify({
        xhrUpload: { id: uploaded.id, matched: downloadedText === payloadText },
        pubImage: image,
      });
    })()
  `);
  if (
    !crossOrigin.xhrUpload?.id ||
    !crossOrigin.xhrUpload?.matched ||
    !crossOrigin.pubImage?.complete ||
    !(crossOrigin.pubImage?.naturalWidth > 0) ||
    !(crossOrigin.pubImage?.naturalHeight > 0) ||
    !crossOrigin.pubImage?.src?.startsWith("http://127.0.0.1:")
  ) {
    throw new Error("跨源 XHR 附件上传或 /pub/ 图片加载失败: " + JSON.stringify(crossOrigin));
  }

  const epubImport = await evaluate(`
    (async () => {
      const base = window.neoreadHost?.apiBase || "";
      const token = window.neoreadHost?.token || sessionStorage.getItem("neoread-session");
      const sample = await fetch("/samples/the-art-of-reading.epub");
      const blob = await sample.blob();
      const body = new FormData();
      body.append("file", blob, "the-art-of-reading.epub");
      body.append("library", "books");
      const imported = await fetch(base + "/api/documents", {method: "POST", headers: {Authorization: "Bearer " + token}, body});
      if (!imported.ok) throw new Error("EPUB 导入失败 " + imported.status);
      const doc = await imported.json();
      const created = await fetch(base + "/api/documents/" + encodeURIComponent(doc.id) + "/annotations", {
        method: "POST",
        headers: {
          Authorization: "Bearer " + token,
          "Content-Type": "application/json",
          "X-NeoRead-Undo-Session": "shell-test-session",
        },
        body: JSON.stringify({
          kind: "bookmark",
          location: { type: "epub", href: "OEBPS/ch1.xhtml", progression: 0 },
          quote: "shell test",
        }),
      });
      const requestId = created.headers.get("X-NeoRead-Request-ID") || "";
      if (!created.ok) throw new Error("跨源批注失败 " + created.status);
      const annotation = await created.json();
      const deleted = await fetch(base + "/api/documents/" + encodeURIComponent(doc.id) + "/annotations/" + encodeURIComponent(annotation.id), {
        method: "DELETE",
        headers: {
          Authorization: "Bearer " + token,
          "X-NeoRead-Undo-Session": "shell-test-session",
        },
      });
      if (!deleted.ok) throw new Error("跨源删除批注失败 " + deleted.status);
      return JSON.stringify({ id: doc.id, requestId });
    })()
  `);
  if (!epubImport.id || !epubImport.requestId) {
    throw new Error("跨源批注或 X-NeoRead-Request-ID 暴露失败: " + JSON.stringify(epubImport));
  }

  const epub = await waitFor("EPUB blocks", async () => {
    return evaluate(`
      (async () => {
        const visibleBlocks = document.querySelectorAll("[data-epub-block]").length;
        if (visibleBlocks > 0 && document.body.innerText.includes("从问题开始")) {
          return JSON.stringify({blocks: visibleBlocks, text: document.body.innerText.slice(0, 80)});
        }
        const epubTab = [...document.querySelectorAll("button, [role=tab]")].find((n) => (n.textContent || "").includes("阅读的结构"));
        if (epubTab) epubTab.click();
        const back = [...document.querySelectorAll("button")].find((n) => ["返回文库", "返回书库"].includes(n.getAttribute("aria-label") || ""));
        if (back) back.click();
        await new Promise((resolve) => setTimeout(resolve, 300));
        const books = [...document.querySelectorAll("button")].find((n) => (n.getAttribute("aria-label") || "").includes("切换到书库"));
        if (books) books.click();
        await new Promise((resolve) => setTimeout(resolve, 300));
        const open = [...document.querySelectorAll("button")].find((n) => (n.textContent || "").includes("阅读的结构"));
        if (open) open.click();
        await new Promise((resolve) => setTimeout(resolve, 300));
        const start = [...document.querySelectorAll("button")].find((n) => (n.textContent || "").trim() === "开始阅读" || (n.textContent || "").includes("继续阅读"));
        if (start) start.click();
        await new Promise((resolve) => setTimeout(resolve, 800));
        const blocks = document.querySelectorAll("[data-epub-block]").length;
        return JSON.stringify(blocks > 0 ? {blocks, text: document.body.innerText.slice(0, 80)} : {waiting: true, text: document.body.innerText.slice(0, 160)});
      })()
    `);
  }, 30000);
  if (epub.blocks < 1) throw new Error("EPUB 未渲染章节: " + JSON.stringify(epub));

  const printed = await evaluate(`
    (async () => {
      const pdf = await window.neoreadDesktop.markdownPDF("shell-test", "<html><body><h1>NeoRead</h1></body></html>");
      return JSON.stringify({bytes: pdf.length, head: String.fromCharCode(...pdf.slice(0, 4))});
    })()
  `);
  if (printed.head !== "%PDF" || printed.bytes < 100) {
    throw new Error("Markdown PDF 导出失败");
  }

  console.log(JSON.stringify({ hosted, library, desktop, pdf, crossOrigin, epubImport, epub, printed }, null, 2));
} catch (error) {
  console.error(output.slice(-4000));
  throw error;
} finally {
  child.kill("SIGTERM");
  await rm(socket, { force: true });
}
