import { constants } from "node:fs";
import { lstat, open, realpath } from "node:fs/promises";
import { createServer } from "node:http";
import path from "node:path";
import { pipeline } from "node:stream/promises";

const mimeTypes: Record<string, string> = {
  ".html": "text/html; charset=utf-8",
  ".htm": "text/html; charset=utf-8",
  ".css": "text/css; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".mjs": "text/javascript; charset=utf-8",
  ".json": "application/json; charset=utf-8",
  ".svg": "image/svg+xml",
  ".png": "image/png",
  ".jpg": "image/jpeg",
  ".jpeg": "image/jpeg",
  ".gif": "image/gif",
  ".webp": "image/webp",
  ".ico": "image/x-icon",
  ".woff": "font/woff",
  ".woff2": "font/woff2",
  ".ttf": "font/ttf",
  ".txt": "text/plain; charset=utf-8",
  ".xml": "application/xml; charset=utf-8",
  ".wasm": "application/wasm",
  ".map": "application/json; charset=utf-8",
};

function isInside(root: string, target: string): boolean {
  const relative = path.relative(root, target);
  return relative !== ".." && !relative.startsWith(`..${path.sep}`) && !path.isAbsolute(relative);
}

function isPrivatePreviewComponent(component: string): boolean {
  const name = component.toLowerCase();
  return (
    name === ".blueprint" ||
    name === ".blueprint.json" ||
    name === ".git" ||
    name === ".env" ||
    name.startsWith(".env.") ||
    name === ".dev.vars" ||
    name.startsWith(".dev.vars.") ||
    name === ".npmrc"
  );
}

async function checkedPath(root: string, target: string): Promise<string> {
  if (!isInside(root, target)) throw Object.assign(new Error("Forbidden"), { status: 403 });
  let current = root;
  for (const component of path.relative(root, target).split(path.sep).filter(Boolean)) {
    if (isPrivatePreviewComponent(component)) {
      throw Object.assign(new Error("Not found"), { status: 404 });
    }
    current = path.join(current, component);
    if ((await lstat(current)).isSymbolicLink()) {
      throw Object.assign(new Error("Forbidden"), { status: 403 });
    }
    if (!isInside(root, await realpath(current))) throw Object.assign(new Error("Forbidden"), { status: 403 });
  }
  return target;
}

export async function serveStaticPreview(root: string, port: number, url: string, onReady?: () => void): Promise<number> {
  const canonicalRoot = await realpath(root);
  const server = createServer(async (req, res) => {
    if (req.method !== "GET" && req.method !== "HEAD") {
      res.writeHead(405, { Allow: "GET, HEAD" }).end();
      return;
    }
    const host = req.headers.host;
    if (host !== `127.0.0.1:${port}` && host !== `localhost:${port}` &&
      !(port === 80 && (host === "127.0.0.1" || host === "localhost"))) {
      res.writeHead(421).end();
      return;
    }
    let pathname: string;
    try {
      pathname = decodeURIComponent((req.url ?? "/").split(/[?#]/, 1)[0]);
      if (pathname.includes("\0")) throw new Error("Invalid path");
    } catch {
      res.writeHead(400).end();
      return;
    }
    try {
      let target = await checkedPath(canonicalRoot, path.resolve(canonicalRoot, `.${pathname}`));
      if ((await lstat(target)).isDirectory()) target = await checkedPath(canonicalRoot, path.join(target, "index.html"));
      const file = await open(target, constants.O_RDONLY | (constants.O_NOFOLLOW ?? 0) | constants.O_NONBLOCK);
      try {
        const info = await file.stat();
        if (!info.isFile()) { res.writeHead(404).end(); return; }
        res.writeHead(200, {
          "Content-Type": mimeTypes[path.extname(target).toLowerCase()] ?? "application/octet-stream",
          "Content-Length": info.size,
          "X-Content-Type-Options": "nosniff",
        });
        if (req.method === "HEAD") res.end();
        else await pipeline(file.createReadStream({ autoClose: false }), res);
      } finally {
        await file.close();
      }
    } catch (error) {
      if (res.headersSent) { res.destroy(); return; }
      const failure = error as NodeJS.ErrnoException & { status?: number };
      res.writeHead(failure.status ?? (failure.code === "EACCES" || failure.code === "ELOOP" ? 403 : 404)).end();
    }
  });

  return await new Promise<number>((resolve, reject) => {
    const cleanup = () => {
      process.off("SIGINT", stop);
      process.off("SIGTERM", stop);
    };
    const stop = () => {
      server.close(() => { cleanup(); resolve(0); });
      server.closeAllConnections();
    };
    server.once("error", (error) => { cleanup(); reject(error); });
    process.once("SIGINT", stop);
    process.once("SIGTERM", stop);
    server.listen(port, "127.0.0.1", () => {
      process.stdout.write(`Open ${url}\n`);
      onReady?.();
    });
  });
}
