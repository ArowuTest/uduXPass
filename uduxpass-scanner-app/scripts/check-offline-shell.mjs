// Exercise the production worker, including the asset list injected by Vite.
import { strict as assert } from "node:assert";
import { readFileSync, readdirSync } from "node:fs";
import { runInNewContext } from "node:vm";
import { extname } from "node:path";

const root = "dist/public";
const origin = "https://scanner.example.test";
const code = readFileSync(root + "/service-worker.js", "utf8");
const assets = readdirSync(root + "/assets").filter(name => /\.(js|css)$/.test(name));
assert.ok(assets.some(name => name.endsWith(".js")));
const types = { ".js": "application/javascript", ".css": "text/css", ".html": "text/html" };

function worker(broken = false) {
  const listeners = {};
  const entries = new Map();
  const removed = [];
  const cache = {
    put: async (file, response) => entries.set(file, response),
    match: async file => entries.get(file),
  };
  const self = {
    location: { origin },
    addEventListener: (name, listener) => { listeners[name] = listener; },
    skipWaiting: async () => {},
    clients: { claim: async () => {} },
  };
  runInNewContext(code, {
    self, URL, console,
    caches: {
      open: async () => cache,
      keys: async () => ["other-application", "uduxpass-scanner-previous"],
      delete: async key => removed.push(key),
    },
    fetch: async file => new Response(readFileSync(root + file), {
      headers: { "content-type": broken && file.endsWith(".js") ? "text/html" : types[extname(file)] || "application/octet-stream" },
    }),
  });
  function dispatch(name, path = "/", mode = "cors") {
    let result;
    const respond = promise => { result = promise; };
    listeners[name]({ waitUntil: respond, respondWith: respond,
      request: { url: new URL(path, origin).href, headers: new Headers(), method: "GET", mode } });
    return result;
  }
  return { dispatch, entries, removed };
}

const { dispatch, entries, removed } = worker();
await dispatch("install");
await dispatch("activate");
assert.deepEqual(removed, ["uduxpass-scanner-previous"]);
for (const name of assets) assert.ok(entries.has("/assets/" + name), name);
for (const path of ["/scan", "/login", "/history", "/conflicts", "/dashboard"]) {
  assert.equal(await dispatch("fetch", path, "navigate"), entries.get("/index.html"));
}
for (const path of ["/v1/scanner/auth/me", "/api/private", "https://other.example.test/index.html"]) {
  assert.equal(dispatch("fetch", path), undefined);
}
const invalid = worker(true);
await assert.rejects(invalid.dispatch("install"), /Invalid scanner asset/);
assert.equal(invalid.entries.size, 0);
console.log("Scanner cache checks passed");
