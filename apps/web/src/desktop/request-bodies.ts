/**
 * WebKit hands a custom scheme handler no body for requests whose body is
 * backed by a Blob: a File, a Blob, or FormData holding either arrives
 * empty at mygo://. Strings and buffers arrive whole. So on the app's own
 * origin such bodies are encoded into a buffer first, keeping the content
 * type, multipart boundary included, that the browser would have sent.
 */

function blobBacked(body: unknown): body is Blob | FormData {
  return body instanceof Blob || body instanceof FormData;
}

function sameOrigin(url: string | URL): boolean {
  try {
    return new URL(url, location.href).origin === location.origin;
  } catch {
    return false;
  }
}

/** The bytes and content type the browser would send for `body`. */
export async function encodeBody(
  body: Blob | FormData,
): Promise<{ bytes: ArrayBuffer; type: string }> {
  const request = new Request(location.href, { method: "POST", body });
  return {
    bytes: await request.arrayBuffer(),
    type: request.headers.get("Content-Type") || "",
  };
}

function requestURL(input: RequestInfo | URL): string | URL {
  return input instanceof Request ? input.url : input;
}

export function installRequestBodies(): void {
  const fetchOriginal = window.fetch.bind(window);
  window.fetch = async (input, init) => {
    if (init && blobBacked(init.body) && sameOrigin(requestURL(input))) {
      const { bytes, type } = await encodeBody(init.body);
      const headers = new Headers(init.headers);
      if (type && !headers.has("Content-Type"))
        headers.set("Content-Type", type);
      return fetchOriginal(input, { ...init, body: bytes, headers });
    }
    if (
      input instanceof Request &&
      !init &&
      input.body &&
      sameOrigin(input.url)
    ) {
      // A Request built with a Blob body streams it; read it here instead.
      const bytes = await input.clone().arrayBuffer();
      return fetchOriginal(new Request(input, { body: bytes }));
    }
    return fetchOriginal(input, init);
  };

  const opened = new WeakMap<XMLHttpRequest, string | URL>();
  const open = XMLHttpRequest.prototype.open;
  XMLHttpRequest.prototype.open = function (
    this: XMLHttpRequest,
    ...args: Parameters<XMLHttpRequest["open"]>
  ) {
    opened.set(this, args[1]);
    return open.apply(this, args as Parameters<typeof open>);
  } as XMLHttpRequest["open"];
  const setHeader = XMLHttpRequest.prototype.setRequestHeader;
  const typed = new WeakSet<XMLHttpRequest>();
  XMLHttpRequest.prototype.setRequestHeader = function (
    this: XMLHttpRequest,
    name: string,
    value: string,
  ) {
    if (name.toLowerCase() === "content-type") typed.add(this);
    return setHeader.call(this, name, value);
  };
  const send = XMLHttpRequest.prototype.send;
  XMLHttpRequest.prototype.send = function (
    this: XMLHttpRequest,
    body?: Document | XMLHttpRequestBodyInit | null,
  ) {
    const url = opened.get(this);
    if (!blobBacked(body) || url === undefined || !sameOrigin(url)) {
      return send.call(this, body);
    }
    encodeBody(body).then(
      ({ bytes, type }) => {
        // The page may have aborted while the body was read.
        if (this.readyState !== XMLHttpRequest.OPENED) return;
        if (type && !typed.has(this))
          setHeader.call(this, "Content-Type", type);
        send.call(this, bytes);
      },
      () => {
        if (this.readyState !== XMLHttpRequest.OPENED) return;
        this.dispatchEvent(new ProgressEvent("error"));
      },
    );
  };
}
