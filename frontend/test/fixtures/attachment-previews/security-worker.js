async function blocked(action) {
  try {
    await action();
    return false;
  } catch {
    return true;
  }
}

self.onmessage = async ({ data: { httpURL, socketURL } }) => {
  self.postMessage({
    fetch: await blocked(() => fetch(httpURL)),
    xhr: await blocked(
      () =>
        new Promise((resolve, reject) => {
          const request = new XMLHttpRequest();
          request.open("GET", httpURL);
          request.onload = resolve;
          request.onerror = reject;
          request.send();
        })
    ),
    webSocket: await blocked(
      () =>
        new Promise((resolve, reject) => {
          const socket = new WebSocket(socketURL);
          socket.onopen = resolve;
          socket.onerror = reject;
        })
    ),
    importScripts: await blocked(() => self.importScripts(httpURL)),
    eval: await blocked(() => new Function("return 1")()),
    wasm: await blocked(() => WebAssembly.compile(new Uint8Array([0, 97, 115, 109, 1, 0, 0, 0]))),
  });
};
