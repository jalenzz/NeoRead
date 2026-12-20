import { isMyGo } from "mygo-runtime";
import { installRequestBodies } from "./request-bodies";
import type { CiteEvent } from "@neoread/api";
import type { CitePluginStatus } from "../cite/plugins";
import type {
  CommandLineStatus,
  NeoReadLinkTarget,
  ProxyCheckResult,
  ProxySettings,
  ProxySettingsState,
  UpdateProgress,
} from "@neoread/core";
import { Desktop, events } from "./mygo";

export type NeoreadDesktop = NonNullable<Window["neoreadDesktop"]>;

/** Go's []byte crosses the MyGo bridge as base64. */
export function toBase64(bytes: Uint8Array): string {
  let binary = "";
  const chunk = 0x8000;
  for (let i = 0; i < bytes.length; i += chunk) {
    binary += String.fromCharCode(...bytes.subarray(i, i + chunk));
  }
  return btoa(binary);
}

export function fromBase64(value: string): Uint8Array {
  const binary = atob(value);
  const out = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i++) out[i] = binary.charCodeAt(i);
  return out;
}

type Listener<T> = ((value: T) => void) | undefined;

/**
 * The macOS desktop bridge: the renderer's desktop interface, implemented
 * with the client `mygo generate` writes for the Go `Desktop` service.
 */
export function createMygoDesktop(
  startupAppearance?: NeoreadDesktop["startupAppearance"],
): NeoreadDesktop {
  let close: (() => Promise<void | { noteSaveDiscarded: boolean }>) | undefined;
  let files: Listener<{
    documents: string[];
    large: Array<{ id: string; name: string; pages: number }>;
  }>;
  let library: (() => void) | undefined;
  let citation: Listener<CiteEvent>;
  let link: Listener<NeoReadLinkTarget>;
  let update: Listener<UpdateProgress | null>;
  const localFiles = new WeakSet<File>();
  const rememberLocalFiles = (list: FileList | null | undefined) => {
    if (!list) return;
    for (const file of Array.from(list)) localFiles.add(file);
  };
  document.addEventListener(
    "change",
    (event) => {
      const target = event.target as HTMLInputElement | null;
      if (target?.files) rememberLocalFiles(target.files);
    },
    true,
  );
  document.addEventListener(
    "drop",
    (event) => rememberLocalFiles(event.dataTransfer?.files),
    true,
  );
  events.neoreadFlush.on(() => {
    Promise.resolve()
      .then(() => (close ? close() : undefined))
      .then(
        (result) => Desktop.flushed("", !!(result && result.noteSaveDiscarded)),
        (error: unknown) =>
          Desktop.flushed(
            error instanceof Error ? error.message : String(error),
            false,
          ),
      );
  });
  events.neoreadOpenFiles.on((opened) => files?.(opened));
  events.neoreadLibraryChanged.on(() => library?.());
  events.neoreadCitationEvent.on((event) => citation?.(event as CiteEvent));
  events.neoreadOpenLink.on((target) => link?.(target));
  events.neoreadUpdateProgress.on((progress) =>
    update?.(progress as UpdateProgress | null),
  );
  const listen = <T>(
    set: (value: T | undefined) => void,
    get: () => T | undefined,
    callback: T,
  ) => {
    set(callback);
    return () => {
      if (get() === callback) set(undefined);
    };
  };
  return {
    platform: "darwin",
    startupAppearance,
    saveExportFile: (name, bytes) =>
      Desktop.saveExportFile(name, toBase64(bytes)),
    markdownPDF: async (id, html) =>
      fromBase64(await Desktop.markdownPDF(id, html)),
    cancelMarkdownPDF: (id) => Desktop.cancelMarkdownPDF(id),
    writeClipboardText: (text) => Desktop.writeClipboardText(text),
    writeClipboardImage: (data, text) =>
      Desktop.writeClipboardImage(toBase64(data), text),
    setAppearance: (appearance, palettes) =>
      Desktop.setAppearance(appearance, palettes ?? {}),
    importFiles: (libraryName, folder = "") =>
      Desktop.importFiles(libraryName, folder),
    importLargePapers: (ids, libraryName, folder = "") =>
      Desktop.importLargePapers(ids, libraryName, folder),
    showDocumentFile: (id, type) => Desktop.showDocumentFile(id, type),
    openDocumentFile: (id, type) => Desktop.openDocumentFile(id, type),
    openExternal: (url) => Desktop.openExternal(url),
    exportDiagnostics: () => Desktop.exportDiagnostics(),
    recordDiagnostic: (event) => {
      void Desktop.recordDiagnostic({ ...(event ?? {}) });
    },
    diagnosticSettings: (settings) => {
      void Desktop.diagnosticSettings(
        (settings ?? {}) as Record<string, unknown>,
      );
    },
    proxySettings: async () =>
      (await Desktop.proxySettings()) as ProxySettingsState,
    saveProxySettings: async (settings: ProxySettings) =>
      (await Desktop.saveProxySettings(settings)) as ProxySettingsState,
    checkProxy: async (settings: ProxySettings) =>
      (await Desktop.checkProxy(settings)) as ProxyCheckResult,
    restart: () => Desktop.restart(),
    checkForUpdates: () => Desktop.checkForUpdates(),
    onUpdateProgress: (callback) =>
      listen(
        (v) => (update = v),
        () => update,
        callback,
      ),
    setDocumentTabActive: (active) => Desktop.setDocumentTabActive(active),
    findEndNoteLibraries: (id) => Desktop.findEndNoteLibraries(id),
    cancelEndNoteSearch: (id) => Desktop.cancelEndNoteSearch(id),
    chooseEndNoteLibrary: async (directory = false) =>
      (await Desktop.chooseEndNoteLibrary(directory)) || null,
    chooseChatWorkDirectory: async () =>
      (await Desktop.chooseChatWorkDirectory()) || null,
    chooseZoteroDirectory: async () =>
      (await Desktop.chooseZoteroDirectory()) || null,
    citePlugins: async () =>
      (await Desktop.citePlugins()) as CitePluginStatus[],
    authorizeWordPluginAccess: () => Desktop.authorizeWordPluginAccess(),
    installCitePlugin: async (kind) =>
      (await Desktop.installCitePlugin(kind)) as CitePluginStatus[],
    uninstallCitePlugin: async (kind) =>
      (await Desktop.uninstallCitePlugin(kind)) as CitePluginStatus[],
    chatFileHasPath: (file) => !!file && localFiles.has(file),
    rememberChatFile: async (ids, file) => {
      if (!file || !localFiles.has(file)) return;
      const bytes = new Uint8Array(await file.arrayBuffer());
      await Desktop.rememberChatFileBytes(ids, file.name, toBase64(bytes));
    },
    chatFilesKnown: (ids) => Desktop.chatFilesKnown(ids),
    openChatFile: (id) => Desktop.openChatFile(id),
    openPaperAttachment: async (documentId, attachmentId) =>
      (await Desktop.openPaperAttachment(documentId, attachmentId)) as
        "opened" | "unsupported",
    commandLine: async () => (await Desktop.commandLine()) as CommandLineStatus,
    setCommandLine: async (installed) =>
      (await Desktop.setCommandLine(installed)) as CommandLineStatus,
    libraryLocation: () => Desktop.libraryLocation(),
    libraryWarning: () => Desktop.libraryWarning(),
    importLibrary: () => Desktop.importLibrary(),
    resetLibrary: () => Desktop.resetLibrary(),
    moveLibrary: () => Desktop.moveLibrary(),
    focusWindow: () => Desktop.focusWindow(),
    setCitationVisible: (visible) => Desktop.setCitationVisible(visible),
    setCitationSize: (width, height) => Desktop.setCitationSize(width, height),
    completeCitation: (transaction, error) =>
      Desktop.completeCitation(transaction, error),
    onCitationEvent: (callback) => {
      const off = listen(
        (v) => (citation = v),
        () => citation,
        callback,
      );
      void Desktop.citationReady();
      return off;
    },
    onOpenLink: (callback) => {
      const off = listen(
        (v) => (link = v),
        () => link,
        callback,
      );
      void Desktop.takeLinks().then((targets) => targets.forEach(callback));
      return off;
    },
    onOpenFiles: (callback) => {
      const off = listen(
        (v) => (files = v),
        () => files,
        callback,
      );
      void Desktop.takeOpenedFiles().then((batches) =>
        batches.forEach(callback),
      );
      return off;
    },
    onBeforeClose: (callback) =>
      listen(
        (v) => (close = v),
        () => close,
        callback,
      ),
    onLibraryChanged: (callback) =>
      listen(
        (v) => (library = v),
        () => library,
        callback,
      ),
  };
}

declare global {
  interface Window {
    __NEOREAD_STARTUP_APPEARANCE__?: NeoreadDesktop["startupAppearance"];
  }
}

/** Installs the macOS bridge when the renderer runs in a MyGo window. */
export function installMygoDesktop(): void {
  if (!isMyGo() || window.neoreadDesktop) return;
  installRequestBodies();
  window.neoreadDesktop = createMygoDesktop(
    window.__NEOREAD_STARTUP_APPEARANCE__,
  );
}
