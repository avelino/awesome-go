import assert from "node:assert/strict";
import { afterEach, beforeEach, describe, it } from "node:test";
import handler, { config, resetCacheForTests } from "../functions/mcp.mts";
import {
  ORIGIN,
  bulk,
  categories,
  chi,
  cobra,
  etagFor,
  failAll,
  gin,
  installFetch,
  llmsTxt,
  mux,
  pgx,
  serve,
  sqlx,
} from "./fixtures.mts";
import type { FetchMock } from "./fixtures.mts";

const MCP_URL = `${ORIGIN}/mcp`;
const PACKAGES_URL = `${ORIGIN}/api/packages.json`;
const CATEGORIES_URL = `${ORIGIN}/api/categories.json`;
const LLMS_URL = `${ORIGIN}/llms.txt`;
const TTL_PLUS = 11 * 60_000;
const NOW = 1_700_000_000_000;

let mock: FetchMock;

beforeEach(() => {
  resetCacheForTests();
  mock = installFetch();
  serve(mock, ORIGIN);
});

afterEach(() => {
  mock.restore();
});

type PostOptions = { url?: string; method?: string; headers?: Record<string, string> };

function post(body: unknown, opts: PostOptions = {}): Promise<Response> {
  const text = typeof body === "string" ? body : JSON.stringify(body);
  return Promise.resolve(
    handler(
      new Request(opts.url ?? MCP_URL, {
        method: opts.method ?? "POST",
        headers: { "content-type": "application/json", accept: "application/json", ...opts.headers },
        body: text,
      }),
    ),
  );
}

async function rpc(method: string, params?: unknown, opts: PostOptions & { id?: unknown } = {}): Promise<any> {
  const msg: Record<string, unknown> = { jsonrpc: "2.0", id: opts.id ?? 1, method };
  if (params !== undefined) msg.params = params;
  return (await post(msg, opts)).json();
}

async function callTool(name: string, args?: unknown, opts: PostOptions = {}): Promise<any> {
  const msg = await rpc("tools/call", { name, arguments: args }, opts);
  assert.equal(msg.error, undefined, `unexpected JSON-RPC error: ${JSON.stringify(msg.error)}`);
  return msg.result;
}

/** Calls a tool that must succeed and returns its structured data. */
async function ok(name: string, args?: unknown, opts: PostOptions = {}): Promise<any> {
  const result = await callTool(name, args, opts);
  assert.notEqual(result.isError, true, result.content?.[0]?.text);
  return result.structuredContent;
}

/** Calls a tool that must report an input error and returns its text. */
async function fails(name: string, args?: unknown): Promise<string> {
  const result = await callTool(name, args);
  assert.equal(result.isError, true);
  assert.equal(result.content[0].type, "text");
  assert.ok(result.content[0].text.length > 0);
  return result.content[0].text;
}

const titles = (data: { results?: any[]; packages?: any[] }) => (data.results ?? data.packages ?? []).map((p) => p.title);
const slugsOf = (matches: any[]) => matches.map((m) => m.slug);

describe("transport", () => {
  it("exports a config", () => {
    assert.ok(config);
  });

  it("answers OPTIONS with CORS headers", async () => {
    const res = await handler(new Request(MCP_URL, { method: "OPTIONS" }));
    assert.equal(res.status, 204);
    assert.equal(res.headers.get("access-control-allow-origin"), "*");
    assert.equal(res.headers.get("access-control-allow-methods"), "POST, OPTIONS");
    const allowed = res.headers.get("access-control-allow-headers")?.toLowerCase() ?? "";
    for (const h of ["content-type", "accept", "mcp-protocol-version"]) assert.ok(allowed.includes(h), h);
    assert.ok(res.headers.get("access-control-max-age"));
    assert.equal(await res.text(), "");
  });

  for (const method of ["GET", "DELETE", "PUT"]) {
    it(`rejects ${method} with 405 and Allow`, async () => {
      const res = await handler(new Request(MCP_URL, { method }));
      assert.equal(res.status, 405);
      assert.equal(res.headers.get("allow"), "POST, OPTIONS");
    });
  }

  it("returns JSON with CORS on POST responses", async () => {
    const res = await post({ jsonrpc: "2.0", id: 1, method: "ping" });
    assert.equal(res.status, 200);
    assert.match(res.headers.get("content-type") ?? "", /^application\/json/);
    assert.equal(res.headers.get("access-control-allow-origin"), "*");
  });

  it("returns -32700 with null id on invalid JSON", async () => {
    const res = await post("{not json");
    assert.equal(res.status, 200);
    const msg = await res.json();
    assert.equal(msg.error.code, -32700);
    assert.equal(msg.id, null);
    assert.equal(msg.jsonrpc, "2.0");
  });

  it("rejects an oversized body with 413", async () => {
    const res = await post({ jsonrpc: "2.0", id: 1, method: "ping", params: { pad: "x".repeat(70_000) } });
    assert.equal(res.status, 413);
  });

  it("counts bytes, not characters, for the size limit", async () => {
    const res = await post({ jsonrpc: "2.0", id: 1, method: "ping", params: { pad: "é".repeat(40_000) } });
    assert.equal(res.status, 413);
  });

  it("accepts a body of exactly 65536 bytes", async () => {
    const head = '{"jsonrpc":"2.0","id":1,"method":"ping","params":{"pad":"';
    const tail = '"}}';
    const body = head + "x".repeat(65_536 - head.length - tail.length) + tail;
    assert.equal(Buffer.byteLength(body), 65_536);
    const res = await post(body);
    assert.equal(res.status, 200);
    assert.deepEqual((await res.json()).result, {});
  });

  it("rejects an oversized streamed body without Content-Length", async () => {
    const chunk = new Uint8Array(20_000).fill(0x20);
    const stream = new ReadableStream<Uint8Array>({
      start(controller) {
        for (let i = 0; i < 4; i++) controller.enqueue(chunk);
        controller.close();
      },
    });
    const req = new Request(MCP_URL, { method: "POST", body: stream, duplex: "half" } as RequestInit);
    assert.equal(req.headers.get("content-length"), null);
    assert.equal((await handler(req)).status, 413);
  });

  it("stops reading a streamed body at the limit", async () => {
    let sent = 0;
    let cancelled = false;
    const stream = new ReadableStream<Uint8Array>({
      pull(controller) {
        sent += 20_000;
        if (sent > 2_000_000) controller.close();
        else controller.enqueue(new Uint8Array(20_000).fill(0x20));
      },
      cancel() {
        cancelled = true;
      },
    });
    const req = new Request(MCP_URL, { method: "POST", body: stream, duplex: "half" } as RequestInit);
    assert.equal((await handler(req)).status, 413);
    assert.ok(cancelled, "the stream should be cancelled");
    assert.ok(sent < 200_000, `read ${sent} bytes`);
  });

  it("accepts a message split over several chunks", async () => {
    // The two bytes of "é" end up in different chunks.
    const bytes = new TextEncoder().encode('{"jsonrpc":"2.0","id":"é","method":"ping"}');
    const cut = bytes.indexOf(0xc3) + 1;
    const stream = new ReadableStream<Uint8Array>({
      start(controller) {
        controller.enqueue(bytes.slice(0, cut));
        controller.enqueue(bytes.slice(cut));
        controller.close();
      },
    });
    const req = new Request(MCP_URL, { method: "POST", body: stream, duplex: "half" } as RequestInit);
    assert.equal((await (await handler(req)).json()).id, "é");
  });

  it("rejects a declared Content-Length above the limit", async (t) => {
    let req: Request;
    try {
      req = new Request(MCP_URL, { method: "POST", body: "{}", headers: { "content-length": "70000" } });
    } catch {
      t.skip("Request refuses a manual Content-Length");
      return;
    }
    assert.equal((await handler(req)).status, 413);
  });

  it("returns 202 with an empty body for a notification", async () => {
    const res = await post({ jsonrpc: "2.0", method: "notifications/initialized" });
    assert.equal(res.status, 202);
    assert.equal(await res.text(), "");
  });

  it("returns 202 for a batch of only notifications", async () => {
    const res = await post([
      { jsonrpc: "2.0", method: "notifications/initialized" },
      { jsonrpc: "2.0", method: "notifications/cancelled", params: {} },
    ]);
    assert.equal(res.status, 202);
    assert.equal(await res.text(), "");
  });

  it("answers a mixed batch only for requests", async () => {
    const res = await post([
      { jsonrpc: "2.0", id: 1, method: "ping" },
      { jsonrpc: "2.0", method: "notifications/initialized" },
      { jsonrpc: "2.0", id: "two", method: "nope" },
    ]);
    const msgs = await res.json();
    assert.ok(Array.isArray(msgs));
    assert.equal(msgs.length, 2);
    assert.deepEqual(msgs[0].result, {});
    assert.equal(msgs[0].id, 1);
    assert.equal(msgs[1].error.code, -32601);
    assert.equal(msgs[1].id, "two");
  });

  it("returns a single -32600 object for an empty batch", async () => {
    const msg = await (await post([])).json();
    assert.ok(!Array.isArray(msg));
    assert.equal(msg.error.code, -32600);
  });

  it("answers a batch of 20 and rejects a larger one with a single -32600", async () => {
    const batch = (n: number) => Array.from({ length: n }, (_, i) => ({ jsonrpc: "2.0", id: i, method: "ping" }));
    assert.equal((await (await post(batch(20))).json()).length, 20);

    const msg = await (await post(batch(21))).json();
    assert.ok(!Array.isArray(msg));
    assert.equal(msg.error.code, -32600);
    assert.match(msg.error.message, /20/);
  });

  for (const [label, body] of [
    ["a number", "42"],
    ["a string", '"hello"'],
    ["null", "null"],
  ] as const) {
    it(`returns -32600 for ${label} as the message`, async () => {
      const msg = await (await post(body)).json();
      assert.equal(msg.error.code, -32600);
    });
  }

  it("returns -32600 when jsonrpc is missing or not 2.0", async () => {
    assert.equal((await (await post({ id: 1, method: "ping" })).json()).error.code, -32600);
    assert.equal((await (await post({ jsonrpc: "1.0", id: 1, method: "ping" })).json()).error.code, -32600);
  });

  it("returns -32601 for an unknown method and echoes the id", async () => {
    const msg = await rpc("does/not/exist", undefined, { id: "abc" });
    assert.equal(msg.error.code, -32601);
    assert.equal(msg.id, "abc");
  });
});

describe("lifecycle", () => {
  it("echoes supported protocol versions", async () => {
    for (const v of ["2025-03-26", "2025-06-18"]) {
      const msg = await rpc("initialize", { protocolVersion: v, capabilities: {}, clientInfo: { name: "t", version: "1" } });
      assert.equal(msg.result.protocolVersion, v);
    }
  });

  it("falls back to 2025-06-18 for an unknown version", async () => {
    const msg = await rpc("initialize", { protocolVersion: "1999-01-01" });
    assert.equal(msg.result.protocolVersion, "2025-06-18");
  });

  it("describes capabilities and server info", async () => {
    const { result } = await rpc("initialize", { protocolVersion: "2025-06-18" });
    assert.deepEqual(result.capabilities, { tools: {}, resources: {} });
    assert.deepEqual(result.serverInfo, { name: "awesome-go", version: "1.0.0" });
    assert.equal(typeof result.instructions, "string");
    assert.ok(result.instructions.length > 0);
  });

  it("answers ping with an empty result", async () => {
    const msg = await rpc("ping");
    assert.deepEqual(msg.result, {});
    assert.equal(msg.id, 1);
  });

  it("does not fetch for initialize, ping and tools/list", async () => {
    await rpc("initialize", { protocolVersion: "2025-06-18" });
    await rpc("ping");
    await rpc("tools/list");
    assert.equal(mock.calls.length, 0);
  });
});

describe("tools/list and tools/call", () => {
  it("lists exactly the six read-only tools", async () => {
    const { result } = await rpc("tools/list");
    assert.deepEqual(
      result.tools.map((t: any) => t.name).sort(),
      ["compare_packages", "get_category", "get_package", "get_recent_packages", "list_categories", "search_packages"],
    );
    for (const tool of result.tools) {
      assert.equal(tool.inputSchema.type, "object", tool.name);
      assert.equal(typeof tool.description, "string", tool.name);
      assert.deepEqual(
        tool.annotations,
        { ...tool.annotations, readOnlyHint: true, destructiveHint: false, idempotentHint: true, openWorldHint: false },
        tool.name,
      );
    }
  });

  it("requires query in the search_packages schema", async () => {
    const { result } = await rpc("tools/list");
    const search = result.tools.find((t: any) => t.name === "search_packages");
    assert.ok(search.inputSchema.required.includes("query"));
  });

  it("returns text and structured content on success", async () => {
    const result = await callTool("list_categories", {});
    assert.equal(result.content.length, 1);
    assert.equal(result.content[0].type, "text");
    assert.equal(result.content[0].text, JSON.stringify(result.structuredContent, null, 2));
    assert.notEqual(result.isError, true);
  });

  it("rejects a missing or non-string tool name with -32602", async () => {
    assert.equal((await rpc("tools/call", { arguments: {} })).error.code, -32602);
    assert.equal((await rpc("tools/call", { name: 7 })).error.code, -32602);
    assert.equal((await rpc("tools/call")).error.code, -32602);
  });

  it("rejects an unknown tool with -32602", async () => {
    assert.equal((await rpc("tools/call", { name: "delete_everything", arguments: {} })).error.code, -32602);
  });
});

describe("search_packages", () => {
  it("returns compact results with totals", async () => {
    const data = await ok("search_packages", { query: "gin-gonic" });
    assert.equal(data.total, 1);
    assert.equal(data.count, 1);
    const r = data.results[0];
    assert.deepEqual(
      { ...r },
      {
        title: "Gin",
        owner_repo: "gin-gonic/gin",
        url: gin.url,
        repo_url: gin.repo_url,
        category: "Web Frameworks",
        description: gin.description,
        stars: 80000,
        license: "MIT",
        status: "active",
        last_push: "2025-11-01",
      },
    );
  });

  it("matches case-insensitively", async () => {
    assert.deepEqual(titles(await ok("search_packages", { query: "GIN-GONIC" })), ["Gin"]);
    assert.deepEqual(titles(await ok("search_packages", { query: "MARTINI" })), ["Gin"]);
  });

  it("matches topics", async () => {
    assert.deepEqual(titles(await ok("search_packages", { query: "microservices" })), ["Chi"]);
  });

  it("requires every term to match", async () => {
    assert.deepEqual(titles(await ok("search_packages", { query: "http router" })), ["Chi"]);
    assert.equal((await ok("search_packages", { query: "http zzzunknown" })).total, 0);
  });

  it("counts a repeated term once", async () => {
    const once = await ok("search_packages", { query: "http router" });
    assert.deepEqual(await ok("search_packages", { query: "http router http  ROUTER" }), once);
  });

  it("rejects a query above 256 characters", async () => {
    await ok("search_packages", { query: "g ".repeat(128) });
    assert.match(await fails("search_packages", { query: "g ".repeat(129) }), /256/);
  });

  it("ranks title matches above description matches", async () => {
    assert.deepEqual(titles(await ok("search_packages", { query: "cobra" })), ["Cobra", "Proj"]);
  });

  it("ranks topic matches above description matches", async () => {
    assert.deepEqual(titles(await ok("search_packages", { query: "router" })).slice(0, 2), ["Chi", "Mux"]);
    assert.deepEqual(titles(await ok("search_packages", { query: "tooling" })), ["sqlx", "Proj"]);
  });

  it("filters by category including descendants", async () => {
    const parent = await ok("search_packages", { query: "http", category: "web-frameworks" });
    assert.deepEqual(titles(parent).sort(), ["Chi", "Gin"]);
    const child = await ok("search_packages", { query: "http", category: "routers" });
    assert.deepEqual(titles(child), ["Chi"]);
    const deep = await ok("search_packages", { query: "sql", category: "database" });
    assert.deepEqual(titles(deep).sort(), ["pgx", "sqlx"]);
  });

  it("filters by category title including grandchildren", async () => {
    const root = { slug: "web-frameworks", title: "Web Frameworks", description: "", parent: "", count: 2 };
    const middle = { slug: "middlewares", title: "Middlewares", description: "", parent: "web-frameworks", count: 1 };
    const leaf = { slug: "actual-middlewares", title: "Actual middlewares", description: "", parent: "middlewares", count: 1 };
    const deep = {
      ...chi,
      title: "Deep",
      slug: "deep",
      path: "/actual-middlewares/deep/",
      owner_repo: "acme/deep",
      category: "Middlewares",
      subcategory: "Actual middlewares",
      category_slug: "actual-middlewares",
    };
    serve(mock, ORIGIN, { packages: [gin, deep], categories: [root, middle, leaf] });

    const byTitle = await ok("search_packages", { query: "http", category: "Web Frameworks" });
    assert.deepEqual(titles(byTitle).sort(), ["Deep", "Gin"]);
    const bySlug = await ok("search_packages", { query: "http", category: "web-frameworks" });
    assert.deepEqual(titles(bySlug).sort(), ["Deep", "Gin"]);
  });

  it("filters by status", async () => {
    assert.deepEqual(titles(await ok("search_packages", { query: "router", status: "archived" })), ["Mux"]);
    assert.deepEqual(titles(await ok("search_packages", { query: "router", status: "active" })), ["Chi"]);
    assert.deepEqual(titles(await ok("search_packages", { query: "tooling", status: "unknown" })), ["Proj"]);
  });

  it("filters by license", async () => {
    assert.deepEqual(titles(await ok("search_packages", { query: "tooling", license: "Apache-2.0" })), ["Proj"]);
    assert.deepEqual(titles(await ok("search_packages", { query: "tooling", license: "MIT" })), ["sqlx"]);
  });

  it("filters by min_stars", async () => {
    const data = await ok("search_packages", { query: "sql", min_stars: 15_500 });
    assert.equal(data.total, 1);
    assert.equal(data.results[0].owner_repo, "jmoiron/sqlx");
    assert.equal(data.results[0].stars, 16000);
  });

  it("sorts by stars", async () => {
    assert.deepEqual(titles(await ok("search_packages", { query: "router", sort: "stars" })), ["Mux", "Chi"]);
  });

  it("sorts by recent", async () => {
    assert.deepEqual(titles(await ok("search_packages", { query: "http", sort: "recent" })), ["Chi", "Gin"]);
  });

  it("honors limit while keeping the total", async () => {
    const data = await ok("search_packages", { query: "sql", limit: 1 });
    assert.equal(data.total, 3);
    assert.equal(data.count, 1);
    assert.equal(data.results.length, 1);
  });

  it("clamps limit to 50 and defaults to 10", async () => {
    mock.routes.clear();
    serve(mock, ORIGIN, { packages: bulk(60) });
    const clamped = await ok("search_packages", { query: "bulk", limit: 1000 });
    assert.equal(clamped.total, 60);
    assert.equal(clamped.count, 50);
    const dflt = await ok("search_packages", { query: "bulk" });
    assert.equal(dflt.count, 10);
  });

  it("reports an input error for a missing or empty query", async () => {
    await fails("search_packages", {});
    await fails("search_packages", { query: "" });
    await fails("search_packages", undefined);
  });
});

describe("list_categories", () => {
  it("lists every category with a page URL", async () => {
    const data = await ok("list_categories", {});
    assert.equal(data.count, categories.length);
    assert.deepEqual(data.categories.map((c: any) => c.slug), categories.map((c) => c.slug));
    const routers = data.categories.find((c: any) => c.slug === "routers");
    assert.deepEqual(
      { ...routers },
      { slug: "routers", title: "Routers", description: "HTTP routers.", parent: "web-frameworks", count: 2, url: `${ORIGIN}/routers/` },
    );
  });

  it("lists direct children only", async () => {
    const data = await ok("list_categories", { parent: "database" });
    assert.deepEqual(data.categories.map((c: any) => c.slug), ["database-drivers"]);
    assert.equal(data.count, 1);
    const leaf = await ok("list_categories", { parent: "sql-drivers" });
    assert.equal(leaf.count, 0);
  });

  it("reports an input error for an unknown parent", async () => {
    await fails("list_categories", { parent: "no-such-category" });
  });
});

describe("get_category", () => {
  it("includes descendants and subcategories", async () => {
    const data = await ok("get_category", { slug: "web-frameworks" });
    assert.equal(data.category.slug, "web-frameworks");
    assert.deepEqual(data.subcategories.map((c: any) => c.slug), ["routers"]);
    assert.equal(data.total, 3);
    assert.equal(data.count, 3);
    assert.deepEqual(titles(data).sort(), ["Chi", "Gin", "Mux"]);
  });

  it("reaches the third level of the chain", async () => {
    const data = await ok("get_category", { slug: "database" });
    assert.equal(data.total, 2);
    assert.deepEqual(titles(data).sort(), ["pgx", "sqlx"]);
    assert.equal((await ok("get_category", { slug: "sql-drivers" })).total, 2);
  });

  it("sorts by stars, name and recent", async () => {
    assert.deepEqual(titles(await ok("get_category", { slug: "web-frameworks", sort: "stars" })), ["Gin", "Mux", "Chi"]);
    assert.deepEqual(titles(await ok("get_category", { slug: "web-frameworks", sort: "name" })), ["Chi", "Gin", "Mux"]);
    assert.deepEqual(titles(await ok("get_category", { slug: "web-frameworks", sort: "recent" })), ["Chi", "Gin", "Mux"]);
  });

  it("filters by status and limit", async () => {
    const archived = await ok("get_category", { slug: "web-frameworks", status: "archived" });
    assert.deepEqual(titles(archived), ["Mux"]);
    assert.equal(archived.total, 1);
    const limited = await ok("get_category", { slug: "web-frameworks", limit: 2 });
    assert.equal(limited.total, 3);
    assert.equal(limited.count, 2);
  });

  it("suggests slugs for an unknown category", async () => {
    const text = await fails("get_category", { slug: "web-framework" });
    assert.ok(text.includes("web-frameworks"), text);
    await fails("get_category", {});
  });
});

describe("get_package", () => {
  const owners = (data: any) => data.matches.map((m: any) => m.owner_repo);

  it("returns the full record for a slug", async () => {
    const data = await ok("get_package", { identifier: "gin" });
    assert.deepEqual(data.matches, [gin]);
  });

  it("resolves owner/repo case-insensitively", async () => {
    assert.deepEqual(owners(await ok("get_package", { identifier: "GIN-Gonic/Gin" })), ["gin-gonic/gin"]);
  });

  for (const identifier of [
    "https://github.com/gin-gonic/gin",
    "github.com/gin-gonic/gin",
    "http://github.com/gin-gonic/gin/",
    "https://github.com/gin-gonic/gin.git",
    "https://github.com/gin-gonic/gin/tree/master/binding",
  ]) {
    it(`resolves the repo URL ${identifier}`, async () => {
      assert.deepEqual(owners(await ok("get_package", { identifier })), ["gin-gonic/gin"]);
    });
  }

  it("resolves a GitLab nested namespace", async () => {
    for (const identifier of ["https://gitlab.com/group/sub/proj", "gitlab.com/group/sub/proj.git", "group/sub/proj"]) {
      assert.deepEqual(owners(await ok("get_package", { identifier })), ["group/sub/proj"], identifier);
    }
  });

  it("resolves a second README link to a sibling directory in a GitHub project", async () => {
    const gommon = { ...gin, owner_repo: "labstack/gommon", repo_url: "https://github.com/labstack/gommon/tree/master/color" };
    serve(mock, ORIGIN, { packages: [gommon, chi] });
    const identifier = "https://github.com/labstack/gommon/tree/master/bytes";
    assert.deepEqual(owners(await ok("get_package", { identifier })), ["labstack/gommon"]);
    const data = await ok("compare_packages", { packages: [identifier, "chi"] });
    assert.deepEqual(data.table.owner_repo, ["labstack/gommon", "go-chi/chi"]);
    await fails("get_package", { identifier: "https://github.com/labstack/gommon-extra/tree/master/bytes" });
    await fails("get_package", { identifier: "https://gitlab.com/labstack/gommon/tree/master/bytes" });
  });

  it("resolves a GitHub file inside a cataloged directory on the same ref", async () => {
    const repo = "https://github.com/labstack/gommon";
    const gommon = { ...gin, owner_repo: "labstack/gommon", repo_url: repo + "/tree/master/color" };
    serve(mock, ORIGIN, { packages: [gommon, chi] });
    const identifier = repo + "/blob/master/color/color.go#L20";
    assert.deepEqual(owners(await ok("get_package", { identifier })), ["labstack/gommon"]);
    const data = await ok("compare_packages", { packages: [identifier, "chi"] });
    assert.deepEqual(data.table.owner_repo, ["labstack/gommon", "go-chi/chi"]);
    await fails("get_package", { identifier: repo + "/blob/master/colorful/color.go" });
    await fails("get_package", { identifier: repo + "/blob/other/color/color.go" });
    await fails("get_package", { identifier: "https://gitlab.com/labstack/gommon/blob/master/color/color.go" });
  });

  it("resolves a plain repo URL for a package stored with a subpath", async () => {
    const tools = { ...gin, title: "Tools", slug: "tools", owner_repo: "acme/tools", repo_url: "https://github.com/acme/tools/tree/master/cmd" };
    const guide = { ...gin, title: "Guide", slug: "guide", owner_repo: "acme/guide", repo_url: "https://github.com/acme/guide/wiki" };
    serve(mock, ORIGIN, { packages: [gin, tools, guide] });
    for (const identifier of ["https://github.com/acme/tools", "github.com/acme/tools.git", "https://github.com/acme/tools/tree/master/cmd"]) {
      assert.deepEqual(owners(await ok("get_package", { identifier })), ["acme/tools"], identifier);
    }
    assert.deepEqual(owners(await ok("get_package", { identifier: "https://github.com/acme/guide/" })), ["acme/guide"]);
    await fails("get_package", { identifier: "https://github.com/acme" });
  });

  it("resolves an awesome-go.com page URL by path", async () => {
    assert.deepEqual(slugsOf((await ok("get_package", { identifier: "https://awesome-go.com/routers/chi/" })).matches), ["chi"]);
    assert.deepEqual(slugsOf((await ok("get_package", { identifier: "https://awesome-go.com/web-frameworks/gin/" })).matches), ["gin"]);
  });

  it("returns every entry that shares an owner_repo", async () => {
    for (const identifier of ["jmoiron/sqlx", "https://github.com/jmoiron/sqlx"]) {
      const data = await ok("get_package", { identifier });
      assert.deepEqual(slugsOf(data.matches).sort(), ["sqlx", "sqlx-2"], identifier);
    }
  });

  it("reports an input error when nothing matches", async () => {
    await fails("get_package", { identifier: "nobody/nothing" });
    await fails("get_package", {});
  });
});

describe("compare_packages", () => {
  it("prefers the exact repo URL over a related entry regardless of catalog order", async () => {
    const cli = { ...gin, title: "Gin CLI", slug: "gin-cli", repo_url: gin.repo_url + "/tree/main/cli" };
    const packages = [gin.repo_url + ".git/", cli.repo_url + "/?ref=main"];
    for (const entries of [[cli, gin], [gin, cli]]) {
      resetCacheForTests();
      serve(mock, ORIGIN, { packages: entries });
      const data = await ok("compare_packages", { packages });
      assert.deepEqual(data.table.title, ["Gin", "Gin CLI"]);
      assert.equal((await ok("get_package", { identifier: gin.repo_url })).matches.length, 2);
    }
  });

  it("prefers an exact file over its directory and the directory over the repository", async () => {
    const cli = { ...gin, title: "Gin CLI", slug: "gin-cli", repo_url: gin.repo_url + "/tree/main/cli" };
    const cmd = { ...gin, title: "Gin Cmd", slug: "gin-cmd", repo_url: cli.repo_url + "/cmd" };
    const file = { ...gin, title: "Guide", slug: "guide", repo_url: gin.repo_url + "/blob/main/cli/guide.md" };
    const run = gin.repo_url + "/blob/main/cli/cmd/run.go";
    for (const entries of [[gin, cli, cmd, file], [file, cmd, cli, gin]]) {
      resetCacheForTests();
      serve(mock, ORIGIN, { packages: entries });
      const data = await ok("compare_packages", { packages: [file.repo_url, run] });
      assert.deepEqual(data.table.title, ["Guide", "Gin Cmd"]);
      assert.deepEqual(slugsOf((await ok("get_package", { identifier: run })).matches), ["gin-cmd", "gin-cli", "gin"]);
    }
  });

  it("builds a table in the requested order", async () => {
    const data = await ok("compare_packages", { packages: ["gin", "go-chi/chi", "https://github.com/jackc/pgx", "cobra"] });
    assert.equal(data.packages.length, 4);
    assert.deepEqual(data.packages.map((p: any) => p.slug), ["gin", "chi", "pgx", "cobra"]);
    const t = data.table;
    assert.deepEqual(t.title, ["Gin", "Chi", "pgx", "Cobra"]);
    assert.deepEqual(t.owner_repo, ["gin-gonic/gin", "go-chi/chi", "jackc/pgx", "spf13/cobra"]);
    assert.deepEqual(t.stars, [80000, 18000, 12000, 38000]);
    assert.deepEqual(t.forks, [8000, 1000, 900, 2900]);
    assert.deepEqual(t.open_issues, [700, 20, 150, 400]);
    assert.deepEqual(t.license, ["MIT", "MIT", "MIT", "Apache-2.0"]);
    assert.deepEqual(t.status, ["active", "active", "active", "active"]);
    assert.deepEqual(t.archived, [false, false, false, false]);
    assert.deepEqual(t.added_at, ["2015-01-01", "2020-03-10", "2022-05-05", "2023-09-09"]);
    assert.deepEqual(t.category, ["Web Frameworks", "Web Frameworks", "Database Drivers", "Utilities"]);
    assert.deepEqual(t.url, [gin.url, chi.url, pgx.url, cobra.url]);
    assert.deepEqual(t.last_push, ["2025-11-01", "2025-12-01", "2025-10-10", "2025-09-09"]);
  });

  it("asks for a specific package when repositories share a title", async () => {
    const first = { ...gin, title: "decimal", slug: "decimal-shopspring-github", owner_repo: "shopspring/decimal" };
    const second = { ...chi, title: "decimal", slug: "decimal-govalues-github", owner_repo: "govalues/decimal" };
    serve(mock, ORIGIN, { packages: [first, second] });

    const message = await fails("compare_packages", { packages: ["DECIMAL", first.owner_repo] });
    assert.ok(message.includes(first.owner_repo), message);
    assert.ok(message.includes(second.owner_repo), message);

    const data = await ok("compare_packages", { packages: [second.slug, first.owner_repo] });
    assert.deepEqual(data.table.owner_repo, [second.owner_repo, first.owner_repo]);
    assert.deepEqual(slugsOf((await ok("get_package", { identifier: "decimal" })).matches), [first.slug, second.slug]);
  });

  it("accepts exactly two packages", async () => {
    const data = await ok("compare_packages", { packages: ["gin", "mux"] });
    assert.deepEqual(data.table.archived, [false, true]);
    assert.deepEqual(data.table.status, ["active", "archived"]);
  });

  it("reports an input error for the wrong number of packages", async () => {
    await fails("compare_packages", { packages: ["gin"] });
    await fails("compare_packages", { packages: ["gin", "chi", "pgx", "cobra", "mux"] });
    await fails("compare_packages", { packages: [] });
  });

  it("reports an input error for an unresolved identifier", async () => {
    await fails("compare_packages", { packages: ["gin", "nobody/nothing"] });
  });

  it("reports an input error when packages is not an array", async () => {
    await fails("compare_packages", { packages: "gin,chi" });
    await fails("compare_packages", {});
  });
});

describe("get_recent_packages", () => {
  it("keeps category and limit requests separate across catalog refreshes", async (t) => {
    t.mock.timers.enable({ apis: ["Date"], now: NOW });
    const recent = (args: Record<string, unknown>) => ok("get_recent_packages", args);
    const web = { category: "web-frameworks" };
    assert.deepEqual(titles(await recent(web)), ["Chi", "Gin"]);
    assert.deepEqual(titles(await recent({ limit: 1 })), ["Proj"]);
    assert.deepEqual(titles(await recent(web)), ["Chi", "Gin"]);
    assert.equal((await recent({})).count, 7);

    serve(mock, ORIGIN, { packages: [cobra], version: "v2" });
    t.mock.timers.tick(TTL_PLUS);
    assert.deepEqual(titles(await recent({})), ["Cobra"]);
  });

  it("sorts by added_at then stars and skips undated entries", async () => {
    const data = await ok("get_recent_packages", {});
    assert.equal(data.total, 7);
    assert.equal(data.count, 7);
    assert.deepEqual(titles(data), ["Proj", "Cobra", "pgx", "Chi", "sqlx", "sqlx", "Gin"]);
    assert.ok(!titles(data).includes("Mux"));
    assert.deepEqual(
      data.results.filter((r: any) => r.owner_repo === "jmoiron/sqlx").map((r: any) => r.stars),
      [16000, 15000],
    );
  });

  it("honors limit", async () => {
    const data = await ok("get_recent_packages", { limit: 3 });
    assert.equal(data.total, 7);
    assert.equal(data.count, 3);
    assert.deepEqual(titles(data), ["Proj", "Cobra", "pgx"]);
  });

  it("filters by category with descendants", async () => {
    const data = await ok("get_recent_packages", { category: "web-frameworks" });
    assert.equal(data.total, 2);
    assert.deepEqual(titles(data), ["Chi", "Gin"]);
  });

  it("clamps limit to 50", async () => {
    mock.routes.clear();
    serve(mock, ORIGIN, { packages: bulk(60) });
    assert.equal((await ok("get_recent_packages", { limit: 500 })).count, 50);
    assert.equal((await ok("get_recent_packages", {})).count, 10);
  });
});

describe("resources", () => {
  it("lists the two resources", async () => {
    const { result } = await rpc("resources/list");
    const byUri = Object.fromEntries(result.resources.map((r: any) => [r.uri, r]));
    assert.deepEqual(Object.keys(byUri).sort(), ["awesome-go://categories", "awesome-go://llms.txt"]);
    assert.equal(byUri["awesome-go://llms.txt"].mimeType, "text/plain");
    assert.equal(byUri["awesome-go://categories"].mimeType, "application/json");
    for (const r of result.resources) {
      for (const key of ["name", "title", "description"]) assert.equal(typeof r[key], "string", `${r.uri} ${key}`);
    }
    assert.equal(mock.calls.length, 0);
  });

  it("reads llms.txt verbatim", async () => {
    const { result } = await rpc("resources/read", { uri: "awesome-go://llms.txt" });
    assert.equal(result.contents.length, 1);
    assert.equal(result.contents[0].uri, "awesome-go://llms.txt");
    assert.equal(result.contents[0].mimeType, "text/plain");
    assert.equal(result.contents[0].text, llmsTxt);
  });

  it("reads the categories as JSON", async () => {
    const { result } = await rpc("resources/read", { uri: "awesome-go://categories" });
    assert.equal(result.contents[0].uri, "awesome-go://categories");
    assert.equal(result.contents[0].mimeType, "application/json");
    assert.deepEqual(JSON.parse(result.contents[0].text), categories);
  });

  it("rejects an unknown or missing uri with -32602", async () => {
    assert.equal((await rpc("resources/read", { uri: "awesome-go://nope" })).error.code, -32602);
    assert.equal((await rpc("resources/read", {})).error.code, -32602);
    assert.equal((await rpc("resources/read")).error.code, -32602);
  });
});

describe("data origin", () => {
  it("fetches the data files from the request origin when it is https", async () => {
    serve(mock, "https://preview.example.com");
    await ok("list_categories", {}, { url: "https://preview.example.com/mcp" });
    assert.ok(mock.callsTo("https://preview.example.com/api/categories.json").length >= 1);
    assert.ok(mock.calls.every((c) => c.url.startsWith("https://preview.example.com/")));
  });

  it("allows http on localhost and 127.0.0.1", async () => {
    for (const origin of ["http://localhost:8888", "http://127.0.0.1:9999"]) {
      resetCacheForTests();
      mock.calls.length = 0;
      serve(mock, origin);
      await ok("search_packages", { query: "gin" }, { url: `${origin}/mcp` });
      assert.ok(mock.callsTo(`${origin}/api/packages.json`).length === 1, origin);
      assert.ok(mock.calls.every((c) => c.url.startsWith(origin + "/")), origin);
    }
  });

  it("uses awesome-go.com for any other http origin", async () => {
    serve(mock, "http://evil.example");
    await ok("search_packages", { query: "gin" }, { url: "http://evil.example/mcp" });
    assert.ok(mock.calls.length > 0);
    assert.ok(mock.calls.every((c) => c.url.startsWith(`${ORIGIN}/`)));
  });

  it("falls back to awesome-go.com when the origin answers 500", async () => {
    failAll(mock, "https://preview.example.com", "500");
    const data = await ok("search_packages", { query: "gin" }, { url: "https://preview.example.com/mcp" });
    assert.deepEqual(titles(data), ["Gin"]);
    assert.ok(mock.callsTo("https://preview.example.com/api/packages.json").length >= 1);
    assert.equal(mock.callsTo(PACKAGES_URL).length, 1);
  });

  it("falls back to awesome-go.com on a network error", async () => {
    failAll(mock, "https://preview.example.com", "network");
    const data = await ok("search_packages", { query: "gin" }, { url: "https://preview.example.com/mcp" });
    assert.deepEqual(titles(data), ["Gin"]);
    assert.equal(mock.callsTo(PACKAGES_URL).length, 1);
  });
});

describe("cache", () => {
  async function touchAllFiles(opts: PostOptions = {}) {
    await ok("search_packages", { query: "gin" }, opts);
    await ok("list_categories", {}, opts);
    await rpc("resources/read", { uri: "awesome-go://llms.txt" }, opts);
  }

  it("fetches each file once within the TTL", async (t) => {
    t.mock.timers.enable({ apis: ["Date"], now: NOW });
    await touchAllFiles();
    t.mock.timers.tick(9 * 60_000);
    await touchAllFiles();
    await ok("get_package", { identifier: "gin" });
    for (const url of [PACKAGES_URL, CATEGORIES_URL, LLMS_URL]) assert.equal(mock.callsTo(url).length, 1, url);
  });

  it("sends If-None-Match after the TTL and keeps data on 304", async (t) => {
    t.mock.timers.enable({ apis: ["Date"], now: NOW });
    await touchAllFiles();
    for (const url of [PACKAGES_URL, CATEGORIES_URL, LLMS_URL]) {
      assert.equal(mock.callsTo(url)[0].headers.get("if-none-match"), null, url);
    }
    t.mock.timers.tick(TTL_PLUS);
    await touchAllFiles();
    for (const [url, path] of [
      [PACKAGES_URL, "/api/packages.json"],
      [CATEGORIES_URL, "/api/categories.json"],
      [LLMS_URL, "/llms.txt"],
    ] as const) {
      const calls = mock.callsTo(url);
      assert.equal(calls.length, 2, url);
      assert.equal(calls[1].headers.get("if-none-match"), etagFor(path), url);
      assert.equal(calls[1].status, 304, url);
    }
    assert.deepEqual(titles(await ok("search_packages", { query: "gin" })), ["Gin"]);
    assert.equal((await ok("list_categories", {})).count, categories.length);
    const { result } = await rpc("resources/read", { uri: "awesome-go://llms.txt" });
    assert.equal(result.contents[0].text, llmsTxt);
  });

  it("replaces the data when the refresh returns 200", async (t) => {
    t.mock.timers.enable({ apis: ["Date"], now: NOW });
    assert.equal((await ok("search_packages", { query: "cobra" })).total, 2);
    serve(mock, ORIGIN, { packages: [cobra], version: "v2" });
    t.mock.timers.tick(TTL_PLUS);
    const data = await ok("search_packages", { query: "cobra" });
    assert.equal(data.total, 1);
    assert.deepEqual(titles(data), ["Cobra"]);
  });

  it("serves stale data when the refresh fails", async (t) => {
    t.mock.timers.enable({ apis: ["Date"], now: NOW });
    assert.deepEqual(titles(await ok("search_packages", { query: "gin" })), ["Gin"]);
    failAll(mock, ORIGIN, "network");
    t.mock.timers.tick(TTL_PLUS);
    assert.deepEqual(titles(await ok("search_packages", { query: "gin" })), ["Gin"]);
    assert.equal(mock.callsTo(PACKAGES_URL).length, 2);
  });

  it("backs off after a failed refresh", async (t) => {
    t.mock.timers.enable({ apis: ["Date"], now: NOW });
    await ok("search_packages", { query: "gin" });
    failAll(mock, ORIGIN, "network");
    t.mock.timers.tick(TTL_PLUS);
    await ok("search_packages", { query: "gin" });
    const after = mock.callsTo(PACKAGES_URL).length;
    t.mock.timers.tick(30_000);
    assert.deepEqual(titles(await ok("search_packages", { query: "gin" })), ["Gin"]);
    assert.equal(mock.callsTo(PACKAGES_URL).length, after);
    t.mock.timers.tick(31_000);
    await ok("search_packages", { query: "gin" });
    assert.ok(mock.callsTo(PACKAGES_URL).length > after);
  });

  it("serves stale data when the refresh answers 500", async (t) => {
    t.mock.timers.enable({ apis: ["Date"], now: NOW });
    await ok("list_categories", {});
    failAll(mock, ORIGIN, "500");
    t.mock.timers.tick(TTL_PLUS);
    assert.equal((await ok("list_categories", {})).count, categories.length);
  });

  it("returns -32603 when there is no cache and the fetch fails", async () => {
    failAll(mock, ORIGIN, "network");
    const msg = await rpc("tools/call", { name: "search_packages", arguments: { query: "gin" } });
    assert.equal(msg.error.code, -32603);
    assert.equal(typeof msg.error.message, "string");
    assert.equal(msg.id, 1);
  });

  it("returns -32603 for a resource read with no cache and a 500", async () => {
    failAll(mock, ORIGIN, "500");
    const msg = await rpc("resources/read", { uri: "awesome-go://categories" });
    assert.equal(msg.error.code, -32603);
  });

  it("recovers once the origin is healthy again", async () => {
    failAll(mock, ORIGIN, "network");
    assert.equal((await rpc("tools/call", { name: "list_categories", arguments: {} })).error.code, -32603);
    serve(mock, ORIGIN);
    assert.equal((await ok("list_categories", {})).count, categories.length);
  });

  it("clears the cache with resetCacheForTests", async () => {
    await ok("list_categories", {});
    resetCacheForTests();
    await ok("list_categories", {});
    assert.equal(mock.callsTo(CATEGORIES_URL).length, 2);
  });
});
