export function apiBaseURL(): string {
  return (process.env.NEXT_PUBLIC_API_URL ?? "http://localhost:8080")
    .replace(/\/(?:api\/)?v1\/?$/, "")
    .replace(/\/$/, "");
}

export function apiV1(path: string): string {
  const normalizedPath = path.startsWith("/") ? path : `/${path}`;
  return `${apiBaseURL()}/v1${normalizedPath}`;
}
