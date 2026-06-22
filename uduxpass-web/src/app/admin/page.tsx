import { redirect } from "next/navigation";

// /admin has no page of its own — the admin surface lives under /admin/dashboard,
// /admin/events, etc. Redirect the bare /admin path (and any post-login landing
// that targets it) to the dashboard so it never 404s.
export default function AdminIndex() {
  redirect("/admin/dashboard");
}
