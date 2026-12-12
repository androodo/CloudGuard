export const hosted = import.meta.env.VITE_BROWSER_DEMO === "true";
declare global {
  interface Window {
    Go: new () => {
      importObject: WebAssembly.Imports;
      run(instance: WebAssembly.Instance): Promise<void>;
    };
    cloudGuard: (
      key: string,
      path: string,
      body: string,
    ) => { body: string; status: number };
  }
}
export async function start() {
  if (!hosted) return;
  const script = document.createElement("script");
  script.src = "./wasm_exec.js";
  await new Promise((resolve, reject) => {
    script.onload = resolve;
    script.onerror = reject;
    document.head.append(script);
  });
  const go = new window.Go();
  const data = await fetch("./engine.wasm");
  const { instance } = await WebAssembly.instantiate(
    await data.arrayBuffer(),
    go.importObject,
  );
  void go.run(instance);
}
