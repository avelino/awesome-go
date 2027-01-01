// Shared fixtures and a fetch mock for the MCP endpoint tests.

export type Pkg = {
  title: string;
  slug: string;
  url: string;
  path: string;
  repo_url: string;
  owner_repo: string;
  category: string;
  category_slug: string;
  subcategory: string;
  description: string;
  stars: number;
  forks: number;
  open_issues: number;
  license: string;
  last_push: string;
  archived: boolean;
  status: string;
  topics: string[];
  added_at: string;
};

export type Cat = {
  slug: string;
  title: string;
  description: string;
  parent: string;
  count: number;
};

export const ORIGIN = "https://awesome-go.com";

function pkg(p: Partial<Pkg> & Pick<Pkg, "title" | "slug" | "repo_url" | "owner_repo" | "category_slug">): Pkg {
  return {
    url: `${ORIGIN}/${p.category_slug}/${p.slug}/`,
    path: `/${p.category_slug}/${p.slug}/`,
    category: "",
    subcategory: "",
    description: "",
    stars: 0,
    forks: 0,
    open_issues: 0,
    license: "",
    last_push: "",
    archived: false,
    status: "unknown",
    topics: [],
    added_at: "",
    ...p,
  };
}

export const gin = pkg({
  title: "Gin",
  slug: "gin",
  repo_url: "https://github.com/gin-gonic/gin",
  owner_repo: "gin-gonic/gin",
  category: "Web Frameworks",
  category_slug: "web-frameworks",
  description: "Fast HTTP web framework with a martini-like API.",
  stars: 80000,
  forks: 8000,
  open_issues: 700,
  license: "MIT",
  last_push: "2025-11-01",
  status: "active",
  topics: ["web", "http"],
  added_at: "2015-01-01",
});

export const chi = pkg({
  title: "Chi",
  slug: "chi",
  repo_url: "https://github.com/go-chi/chi",
  owner_repo: "go-chi/chi",
  category: "Web Frameworks",
  subcategory: "Routers",
  category_slug: "routers",
  description: "Lightweight composable router for building services.",
  stars: 18000,
  forks: 1000,
  open_issues: 20,
  license: "MIT",
  last_push: "2025-12-01",
  status: "active",
  topics: ["router", "http", "microservices"],
  added_at: "2020-03-10",
});

export const mux = pkg({
  title: "Mux",
  slug: "mux",
  repo_url: "https://github.com/gorilla/mux",
  owner_repo: "gorilla/mux",
  category: "Web Frameworks",
  subcategory: "Routers",
  category_slug: "routers",
  description: "Powerful URL router and dispatcher.",
  stars: 20000,
  forks: 1800,
  open_issues: 10,
  license: "BSD-3-Clause",
  last_push: "2021-05-01",
  archived: true,
  status: "archived",
  topics: [],
  added_at: "",
});

export const pgx = pkg({
  title: "pgx",
  slug: "pgx",
  repo_url: "https://github.com/jackc/pgx",
  owner_repo: "jackc/pgx",
  category: "Database Drivers",
  subcategory: "SQL Drivers",
  category_slug: "sql-drivers",
  description: "PostgreSQL driver and toolkit.",
  stars: 12000,
  forks: 900,
  open_issues: 150,
  license: "MIT",
  last_push: "2025-10-10",
  status: "active",
  topics: ["postgres", "driver"],
  added_at: "2022-05-05",
});

export const sqlx = pkg({
  title: "sqlx",
  slug: "sqlx",
  repo_url: "https://github.com/jmoiron/sqlx",
  owner_repo: "jmoiron/sqlx",
  category: "Database Drivers",
  subcategory: "SQL Drivers",
  category_slug: "sql-drivers",
  description: "Extensions to database/sql.",
  stars: 16000,
  forks: 1200,
  open_issues: 300,
  license: "MIT",
  last_push: "2024-01-15",
  status: "quiet",
  topics: ["sql", "tooling"],
  added_at: "2019-07-01",
});

// Same repository listed a second time in another category.
export const sqlx2 = pkg({
  title: "sqlx",
  slug: "sqlx-2",
  repo_url: "https://github.com/jmoiron/sqlx",
  owner_repo: "jmoiron/sqlx",
  category: "Utilities",
  category_slug: "utilities",
  description: "Extensions to database/sql.",
  stars: 15000,
  forks: 1200,
  open_issues: 300,
  license: "MIT",
  last_push: "2024-01-15",
  status: "quiet",
  topics: [],
  added_at: "2019-07-01",
});

export const cobra = pkg({
  title: "Cobra",
  slug: "cobra",
  repo_url: "https://github.com/spf13/cobra",
  owner_repo: "spf13/cobra",
  category: "Utilities",
  category_slug: "utilities",
  description: "Library for creating powerful modern CLI applications.",
  stars: 38000,
  forks: 2900,
  open_issues: 400,
  license: "Apache-2.0",
  last_push: "2025-09-09",
  status: "active",
  topics: ["cli"],
  added_at: "2023-09-09",
});

export const proj = pkg({
  title: "Proj",
  slug: "proj",
  repo_url: "https://gitlab.com/group/sub/proj",
  owner_repo: "group/sub/proj",
  category: "DevOps",
  category_slug: "devops",
  description: "Deployment tooling for CI pipelines, inspired by cobra.",
  stars: 300,
  forks: 20,
  open_issues: 5,
  license: "Apache-2.0",
  last_push: "",
  status: "unknown",
  topics: [],
  added_at: "2024-02-02",
});

export const packages: Pkg[] = [gin, chi, mux, pgx, sqlx, sqlx2, cobra, proj];

export const categories: Cat[] = [
  { slug: "web-frameworks", title: "Web Frameworks", description: "Frameworks for the web.", parent: "", count: 3 },
  { slug: "routers", title: "Routers", description: "HTTP routers.", parent: "web-frameworks", count: 2 },
  { slug: "database", title: "Database", description: "Database tools.", parent: "", count: 2 },
  { slug: "database-drivers", title: "Database Drivers", description: "Drivers.", parent: "database", count: 2 },
  { slug: "sql-drivers", title: "SQL Drivers", description: "SQL drivers.", parent: "database-drivers", count: 2 },
  { slug: "utilities", title: "Utilities", description: "Utility libraries.", parent: "", count: 2 },
  { slug: "devops", title: "DevOps", description: "DevOps tools.", parent: "", count: 1 },
];

export const llmsTxt = "# Awesome Go\n\n> Curated list of Go frameworks.\n\n## Web Frameworks\n- Gin\n";

/** Generates n packages that all match the query "bulk". */
export function bulk(n: number): Pkg[] {
  return Array.from({ length: n }, (_, i) =>
    pkg({
      title: `Bulk ${i}`,
      slug: `bulk-${i}`,
      repo_url: `https://github.com/bulk/pkg${i}`,
      owner_repo: `bulk/pkg${i}`,
      category: "Utilities",
      category_slug: "utilities",
      description: "Bulk package.",
      stars: i,
      status: "active",
      added_at: `2021-01-${String((i % 28) + 1).padStart(2, "0")}`,
    }),
  );
}

export type Call = { url: string; headers: Headers; status?: number };
export type Handler = (call: Call) => Response | Promise<Response>;
export type FetchMock = {
  calls: Call[];
  routes: Map<string, Handler>;
  restore: () => void;
  callsTo: (url: string) => Call[];
};

/** Replaces globalThis.fetch with a lookup in a routes map; unknown URLs answer 404. */
export function installFetch(): FetchMock {
  const original = globalThis.fetch;
  const calls: Call[] = [];
  const routes = new Map<string, Handler>();
  globalThis.fetch = (async (input: string | URL | Request, init?: RequestInit) => {
    const url = typeof input === "string" ? input : input instanceof URL ? input.href : input.url;
    const call: Call = { url, headers: new Headers(init?.headers ?? (input instanceof Request ? input.headers : undefined)) };
    calls.push(call);
    const handler = routes.get(url);
    const res = handler ? await handler(call) : new Response("not found", { status: 404 });
    call.status = res.status;
    return res;
  }) as typeof fetch;
  return {
    calls,
    routes,
    restore: () => {
      globalThis.fetch = original;
    },
    callsTo: (url) => calls.filter((c) => c.url === url),
  };
}

export type ServeOptions = { packages?: Pkg[]; categories?: Cat[]; llms?: string; version?: string };

/** Serves the three data files for an origin; honors If-None-Match with a 304. */
export function serve(mock: FetchMock, origin: string, opts: ServeOptions = {}): void {
  const version = opts.version ?? "v1";
  const files: Array<[string, string, string]> = [
    ["/api/packages.json", JSON.stringify(opts.packages ?? packages), "application/json"],
    ["/api/categories.json", JSON.stringify(opts.categories ?? categories), "application/json"],
    ["/llms.txt", opts.llms ?? llmsTxt, "text/plain; charset=utf-8"],
  ];
  for (const [path, body, type] of files) {
    const etag = `"${path.slice(1).replace(/\W+/g, "-")}-${version}"`;
    mock.routes.set(origin + path, (call) =>
      call.headers.get("if-none-match") === etag
        ? new Response(null, { status: 304, headers: { etag } })
        : new Response(body, { status: 200, headers: { "content-type": type, etag } }),
    );
  }
}

/** Makes every data file of an origin fail with the given behavior. */
export function failAll(mock: FetchMock, origin: string, how: "network" | "500"): void {
  for (const path of ["/api/packages.json", "/api/categories.json", "/llms.txt"]) {
    mock.routes.set(origin + path, () => {
      if (how === "network") throw new TypeError("fetch failed");
      return new Response("boom", { status: 500 });
    });
  }
}

export function etagFor(path: string, version = "v1"): string {
  return `"${path.slice(1).replace(/\W+/g, "-")}-${version}"`;
}
