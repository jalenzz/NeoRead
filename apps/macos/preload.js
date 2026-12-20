(() => {
  const call = (method, ...args) => window.mygo.call("Desktop." + method, ...args);
  const listeners = {
    close: undefined,
    files: undefined,
    library: undefined,
    citation: undefined,
    link: undefined,
    update: undefined,
  };
  const toBase64 = (bytes) => {
    const view = bytes instanceof Uint8Array ? bytes : new Uint8Array(bytes);
    let binary = "";
    const chunk = 0x8000;
    for (let i = 0; i < view.length; i += chunk) {
      binary += String.fromCharCode(...view.subarray(i, i + chunk));
    }
    return btoa(binary);
  };
  const fromBase64 = (value) => {
    const binary = atob(value);
    const out = new Uint8Array(binary.length);
    for (let i = 0; i < binary.length; i++) out[i] = binary.charCodeAt(i);
    return out;
  };
  const localFiles = new WeakSet();
  const rememberLocalFiles = (files) => {
    if (!files) return;
    for (const file of files) localFiles.add(file);
  };
  document.addEventListener(
    "change",
    (event) => {
      const target = event.target;
      if (target && target.files) rememberLocalFiles(target.files);
    },
    true,
  );
  document.addEventListener(
    "drop",
    (event) => {
      if (event.dataTransfer && event.dataTransfer.files)
        rememberLocalFiles(event.dataTransfer.files);
    },
    true,
  );
  window.neoreadDesktop = {
    platform: "darwin",
    startupAppearance: window.__NEOREAD_STARTUP_APPEARANCE__ || undefined,
    saveExportFile: (name, bytes) => call("SaveExportFile", name, toBase64(bytes)),
    markdownPDF: async (id, html) => fromBase64(await call("MarkdownPDF", id, html)),
    cancelMarkdownPDF: (id) => call("CancelMarkdownPDF", id),
    writeClipboardText: (text) => call("WriteClipboardText", text),
    writeClipboardImage: (data, text) =>
      call("WriteClipboardImage", toBase64(data), text),
    setAppearance: (appearance, palettes) =>
      call("SetAppearance", appearance, palettes || {}),
    importFiles: (library, folder = "") => call("ImportFiles", library, folder),
    importLargePapers: (ids, library, folder = "") =>
      call("ImportLargePapers", ids, library, folder),
    showDocumentFile: (id, type) => call("ShowDocumentFile", id, type),
    openDocumentFile: (id, type) => call("OpenDocumentFile", id, type),
    openExternal: (url) => call("OpenExternal", url),
    exportDiagnostics: () => call("ExportDiagnostics"),
    recordDiagnostic: (event) => {
      void call("RecordDiagnostic", event || {});
    },
    diagnosticSettings: (settings) => {
      void call("DiagnosticSettings", settings || {});
    },
    proxySettings: () => call("ProxySettings"),
    saveProxySettings: (settings) => call("SaveProxySettings", settings),
    checkProxy: (settings) => call("CheckProxy", settings),
    restart: () => call("Restart"),
    checkForUpdates: () => call("CheckForUpdates"),
    onUpdateProgress: (callback) => {
      listeners.update = callback;
      return () => {
        if (listeners.update === callback) listeners.update = undefined;
      };
    },
    setDocumentTabActive: (active) => call("SetDocumentTabActive", active),
    findEndNoteLibraries: (id) => call("FindEndNoteLibraries", id),
    cancelEndNoteSearch: (id) => call("CancelEndNoteSearch", id),
    chooseEndNoteLibrary: (directory = false) => call("ChooseEndNoteLibrary", directory),
    chooseChatWorkDirectory: () => call("ChooseChatWorkDirectory"),
    chooseZoteroDirectory: () => call("ChooseZoteroDirectory"),
    citePlugins: () => call("CitePlugins"),
    authorizeWordPluginAccess: () => call("AuthorizeWordPluginAccess"),
    installCitePlugin: (kind) => call("InstallCitePlugin", kind),
    uninstallCitePlugin: (kind) => call("UninstallCitePlugin", kind),
    chatFileHasPath: (file) =>
      !!(
        file &&
        ((typeof file.path === "string" && file.path.startsWith("/")) ||
          localFiles.has(file))
      ),
    rememberChatFile: async (ids, file) => {
      if (file && typeof file.path === "string" && file.path.startsWith("/"))
        return call("RememberChatFile", ids, file.path);
      if (!file || !localFiles.has(file)) return;
      const bytes = new Uint8Array(await file.arrayBuffer());
      return call("RememberChatFileBytes", ids, file.name, toBase64(bytes));
    },
    chatFilesKnown: (ids) => call("ChatFilesKnown", ids),
    openChatFile: (id) => call("OpenChatFile", id),
    openPaperAttachment: (documentId, attachmentId) =>
      call("OpenPaperAttachment", documentId, attachmentId),
    commandLine: () => call("CommandLine"),
    setCommandLine: (installed) => call("SetCommandLine", installed),
    onOpenLink: (callback) => {
      listeners.link = callback;
      void call("TakeLinks").then((targets) => {
        (targets || []).forEach(callback);
      });
      return () => {
        if (listeners.link === callback) listeners.link = undefined;
      };
    },
    libraryLocation: () => call("LibraryLocation"),
    libraryWarning: () => call("LibraryWarning"),
    importLibrary: () => call("ImportLibrary"),
    resetLibrary: () => call("ResetLibrary"),
    moveLibrary: () => call("MoveLibrary"),
    focusWindow: () => call("FocusWindow"),
    setCitationVisible: (visible) => call("SetCitationVisible", visible),
    setCitationSize: (width, height) => call("SetCitationSize", width, height),
    completeCitation: (transaction, error) =>
      call("CompleteCitation", transaction, error),
    onCitationEvent: (callback) => {
      listeners.citation = callback;
      void call("CitationReady");
      return () => {
        if (listeners.citation === callback) listeners.citation = undefined;
      };
    },
    onBeforeClose: (callback) => {
      listeners.close = callback;
      return () => {
        if (listeners.close === callback) listeners.close = undefined;
      };
    },
    onOpenFiles: (callback) => {
      listeners.files = callback;
      void call("TakeOpenedFiles").then((batches) => {
        (batches || []).forEach(callback);
      });
      return () => {
        if (listeners.files === callback) listeners.files = undefined;
      };
    },
    onLibraryChanged: (callback) => {
      listeners.library = callback;
      return () => {
        if (listeners.library === callback) listeners.library = undefined;
      };
    },
  };
  window.mygo.on("neoread:flush", () => {
    const callback = listeners.close;
    Promise.resolve()
      .then(() => (callback ? callback() : undefined))
      .then(
        (result) =>
          call(
            "Flushed",
            "",
            !!(result && result.noteSaveDiscarded),
          ),
        (error) =>
          call(
            "Flushed",
            error && error.message ? error.message : String(error),
            false,
          ),
      );
  });
  window.mygo.on("neoread:open-files", (opened) => {
    listeners.files?.(opened);
  });
  window.mygo.on("neoread:library-changed", () => {
    listeners.library?.();
  });
  window.mygo.on("neoread:citation-event", (event) => {
    listeners.citation?.(event);
  });
  window.mygo.on("neoread:open-link", (target) => {
    listeners.link?.(target);
  });
})();
