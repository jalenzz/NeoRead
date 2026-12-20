(() => {
  const call = (method, ...args) => window.mygo.call("Desktop." + method, ...args);
  const listeners = {
    close: undefined,
    files: undefined,
    library: undefined,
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
  window.neoreadDesktop = {
    platform: "darwin",
    startupAppearance: window.__NEOREAD_STARTUP_APPEARANCE__ || undefined,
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
})();
