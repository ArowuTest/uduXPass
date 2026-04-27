import fs from "node:fs/promises";
import path from "node:path";

const API = (process.env.UDUXPASS_API_URL || "https://uduxpass-api.onrender.com").replace(/\/$/, "");
const WEB = (process.env.UDUXPASS_WEB_URL || "https://uduxpass-web.vercel.app").replace(/\/$/, "");
const SCANNER_WEB = (process.env.UDUXPASS_SCANNER_URL || "https://uduxpass-scanner.vercel.app").replace(/\/$/, "");

const ADMIN_EMAIL = process.env.UDUXPASS_ADMIN_EMAIL;
const ADMIN_PASSWORD = process.env.UDUXPASS_ADMIN_PASSWORD;
const SCANNER_USERNAME = process.env.UDUXPASS_SCANNER_USERNAME;
const SCANNER_PASSWORD = process.env.UDUXPASS_SCANNER_PASSWORD;

const required = {
  UDUXPASS_ADMIN_EMAIL: ADMIN_EMAIL,
  UDUXPASS_ADMIN_PASSWORD: ADMIN_PASSWORD,
  UDUXPASS_SCANNER_USERNAME: SCANNER_USERNAME,
  UDUXPASS_SCANNER_PASSWORD: SCANNER_PASSWORD,
  UDUXPASS_CREATE_TEST_DATA: process.env.UDUXPASS_CREATE_TEST_DATA,
};

for (const [name, value] of Object.entries(required)) {
  if (!value) {
    throw new Error(`Missing ${name}. Set it before running this deployed lifecycle test.`);
  }
}

if (process.env.UDUXPASS_CREATE_TEST_DATA !== "YES") {
  throw new Error("Refusing to create deployed test data unless UDUXPASS_CREATE_TEST_DATA=YES.");
}

const runId = new Date().toISOString().replace(/[-:.TZ]/g, "").slice(0, 14);
const outDir = path.resolve("deployed-e2e-artifacts");
const report = {
  run_id: runId,
  started_at: new Date().toISOString(),
  targets: { api: API, web: WEB, scanner_web: SCANNER_WEB },
  checks: [],
  artifacts: {},
};

function record(name, status, details = {}) {
  report.checks.push({ name, ...details, status, at: new Date().toISOString() });
  console.log(`${status === "pass" ? "PASS" : status === "warn" ? "WARN" : "FAIL"} ${name}`);
}

async function request(method, route, { token, body, headers = {} } = {}) {
  const res = await fetch(`${API}${route}`, {
    method,
    headers: {
      "content-type": "application/json",
      ...(token ? { authorization: `Bearer ${token}` } : {}),
      ...headers,
    },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const text = await res.text();
  let data = {};
  try {
    data = text ? JSON.parse(text) : {};
  } catch {
    data = { text };
  }
  if (!res.ok) {
    const err = new Error(`${method} ${route} failed with ${res.status}`);
    err.status = res.status;
    err.data = data;
    throw err;
  }
  return data;
}

function pickArray(data, paths) {
  for (const parts of paths) {
    let cur = data;
    for (const part of parts) cur = cur?.[part];
    if (Array.isArray(cur)) return cur;
  }
  return [];
}

function firstId(obj) {
  return obj?.id || obj?.event_id || obj?.scanner_id || obj?.ticket_id || null;
}

async function pageProbe(url, expectedText) {
  const res = await fetch(url);
  const text = await res.text();
  const expected = Array.isArray(expectedText) ? expectedText : [expectedText];
  const matched = expected.some((fragment) => text.includes(fragment));
  if (!res.ok || !matched) {
    throw new Error(`Page probe failed for ${url} (${res.status})`);
  }
}

try {
  await fs.mkdir(outDir, { recursive: true });

  await pageProbe(`${WEB}/admin/login`, "Admin Portal");
  await pageProbe(`${WEB}/auth/register`, "Create your account");
  await pageProbe(`${SCANNER_WEB}/login`, ["Scanner", "<div id=\"root\"", "<div id=\"app\""]);
  record("deployed UI routes render", "pass", {
    routes: ["/admin/login", "/auth/register", "scanner:/login"],
  });

  const adminLogin = await request("POST", "/v1/admin/auth/login", {
    body: { email: ADMIN_EMAIL, password: ADMIN_PASSWORD },
  });
  const adminToken = adminLogin.data?.access_token || adminLogin.access_token;
  if (!adminToken) throw new Error("Admin login did not return an access token");
  record("admin authentication", "pass");

  const scannerLogin = await request("POST", "/v1/scanner/auth/login", {
    body: { username: SCANNER_USERNAME, password: SCANNER_PASSWORD },
  });
  const scannerToken = scannerLogin.access_token || scannerLogin.data?.access_token;
  const scanner = scannerLogin.scanner || scannerLogin.data?.scanner;
  const scannerId = firstId(scanner);
  if (!scannerToken || !scannerId) throw new Error("Scanner login did not return scanner identity and token");
  record("scanner authentication", "pass", { scanner_username: SCANNER_USERNAME });

  const categories = await request("GET", "/v1/categories", { token: adminToken });
  const category = pickArray(categories, [["data"], ["data", "categories"]])[0];
  if (!category?.name) throw new Error("No category available for event creation");

  const organizers = await request("GET", "/v1/admin/organizers", { token: adminToken });
  const organizer = pickArray(organizers, [["data"], ["data", "organizers"]])[0];
  if (!organizer?.id) throw new Error("No organizer available for event creation");
  record("admin prerequisites", "pass", { category: category.name, organizer: organizer.name });

  const eventName = `uduXPass E2E Lifecycle ${runId}`;
  const eventDate = new Date(Date.now() + 45 * 24 * 60 * 60 * 1000);
  const createdEvent = await request("POST", "/v1/admin/events", {
    token: adminToken,
    body: {
      organizer_id: organizer.id,
      name: eventName,
      slug: `uduxpass-e2e-${runId}`,
      description: "Automated deployed lifecycle test event. Safe to identify as test data.",
      event_date: eventDate.toISOString(),
      venue_name: "Eko Convention Centre",
      venue_address: "Victoria Island",
      venue_city: "Lagos",
      venue_state: "Lagos",
      venue_country: "Nigeria",
      venue_capacity: 5000,
      event_image_url: "https://images.unsplash.com/photo-1501281668745-f7f57925c3b4?w=1600",
      ticket_tiers: [
        { name: "General", price: 2500, quota: 1000, max_per_order: 4, description: "General entry", sort_order: 1 },
        { name: "VIP", price: 10000, quota: 250, max_per_order: 2, description: "Priority entry", sort_order: 2 },
        { name: "VVIP Table", price: 50000, quota: 25, max_per_order: 1, description: "Premium table package", sort_order: 3 },
      ],
      enable_momo: true,
      enable_paystack: true,
    },
  });
  const event = createdEvent.data?.event || createdEvent.data || createdEvent.event;
  const eventId = firstId(event);
  const eventSlug = event?.slug || `uduxpass-e2e-${runId}`;
  if (!eventId) throw new Error("Event creation did not return an event id");
  record("admin creates event with three ticket tiers", "pass", { event_id: eventId, event_name: eventName });

  await request("POST", `/v1/admin/events/${eventId}/publish`, { token: adminToken });
  record("admin publishes event", "pass", { event_id: eventId });

  const publicEvent = await request("GET", `/v1/events/${eventSlug}`);
  const publicEventData = publicEvent.data || publicEvent.event;
  const tiers = publicEventData?.tiers || publicEventData?.ticket_tiers || [];
  if (tiers.length < 3) throw new Error(`Expected three public tiers, found ${tiers.length}`);
  record("public event exposes multiple ticket tiers", "pass", {
    slug: eventSlug,
    tiers: tiers.map((tier) => tier.name),
  });

  const buyerEmail = `buyer-${runId}@uduxpass-e2e.test`;
  const buyerPassword = `UduXPass-${runId}!`;
  const buyerReg = await request("POST", "/v1/auth/register", {
    body: {
      firstName: "Lifecycle",
      lastName: "Buyer",
      email: buyerEmail,
      password: buyerPassword,
    },
  });
  const buyerToken = buyerReg.data?.access_token || buyerReg.access_token;
  if (!buyerToken) throw new Error("Buyer registration did not return access token");
  record("buyer account created", "pass", { buyer_email: buyerEmail });

  const selectedTiers = tiers.slice(0, 2);
  const order = await request("POST", "/v1/orders", {
    token: buyerToken,
    body: {
      event_id: eventId,
      order_lines: selectedTiers.map((tier, index) => ({
        ticket_tier_id: tier.id,
        quantity: index === 0 ? 2 : 1,
      })),
    },
  });
  const orderData = order.data?.order || order.data || order.order;
  const orderId = firstId(orderData) || order.data?.id;
  if (!orderId) throw new Error("Order creation did not return order id");
  record("buyer creates order across multiple tiers", "pass", { order_id: orderId });

  const confirmed = await request("POST", `/v1/admin/orders/${orderId}/confirm-payment`, {
    token: adminToken,
    body: { payment_reference: `E2E-${runId}`, amount: orderData.total_amount || 0 },
  });
  record("admin confirms payment and ticket generation path", "pass", {
    order_id: orderId,
    tickets_generated: confirmed.data?.tickets_generated ?? confirmed.tickets_generated,
  });

  const ticketsRes = await request("GET", "/v1/user/tickets", { token: buyerToken });
  const tickets = pickArray(ticketsRes, [["data", "items"], ["data", "tickets"], ["items"], ["tickets"]])
    .filter((ticket) => ticket.event_id === eventId || ticket.event_name === eventName);
  if (tickets.length < 3) throw new Error(`Expected at least 3 generated tickets, found ${tickets.length}`);
  record("buyer sees generated tickets", "pass", {
    ticket_count: tickets.length,
    serials: tickets.map((ticket) => ticket.serial_number).filter(Boolean),
  });

  const ticketDetailRes = await request("GET", `/v1/user/tickets/${tickets[0].id}`, { token: buyerToken });
  const ticketDetail = ticketDetailRes.data || ticketDetailRes.ticket;
  if (!ticketDetail?.serial_number || !ticketDetail?.qr_token) {
    throw new Error("Ticket detail did not expose serial number and QR token");
  }
  record("ticket detail includes serial reference and QR token", "pass", {
    serial_number: ticketDetail.serial_number,
    qr_token_length: ticketDetail.qr_token.length,
  });

  try {
    await request("POST", `/v1/admin/scanner-users/${scannerId}/events`, {
      token: adminToken,
      body: { event_id: eventId },
    });
  } catch (err) {
    if (err.status !== 409) throw err;
  }
  record("admin assigns scanner to event", "pass", { scanner_id: scannerId, event_id: eventId });

  try {
    await request("POST", "/v1/scanner/session/end", { token: scannerToken, body: {} });
  } catch {}

  const session = await request("POST", "/v1/scanner/session/start", {
    token: scannerToken,
    body: { event_id: eventId, location: "Gate A" },
  });
  const sessionData = session.data || session.session || session;
  record("scanner starts event session", "pass", { session_id: firstId(sessionData), event_id: eventId });

  const scan1 = await request("POST", "/v1/scanner/validate", {
    token: scannerToken,
    body: { ticket_code: ticketDetail.qr_token, event_id: eventId, notes: "deployed lifecycle first scan" },
  });
  if (!(scan1.valid ?? scan1.data?.valid ?? scan1.success)) {
    throw new Error(`First scan was not accepted: ${JSON.stringify(scan1).slice(0, 300)}`);
  }
  record("scanner accepts first QR scan", "pass", {
    serial_number: scan1.serial_number || scan1.data?.serial_number || ticketDetail.serial_number,
  });

  const scan2 = await request("POST", "/v1/scanner/validate", {
    token: scannerToken,
    body: { ticket_code: ticketDetail.qr_token, event_id: eventId, notes: "deployed lifecycle duplicate scan" },
  });
  const duplicateRejected = scan2.already_validated || scan2.data?.already_validated || scan2.valid === false || scan2.data?.valid === false;
  if (!duplicateRejected) {
    throw new Error(`Duplicate scan was not rejected: ${JSON.stringify(scan2).slice(0, 300)}`);
  }
  record("scanner rejects duplicate QR scan", "pass", {
    message: scan2.message || scan2.data?.message,
  });

  report.finished_at = new Date().toISOString();
  report.status = "pass";
} catch (err) {
  report.finished_at = new Date().toISOString();
  report.status = "fail";
  report.error = {
    message: err.message,
    status: err.status,
    data: err.data,
  };
  record("deployed lifecycle failed", "fail", report.error);
  process.exitCode = 1;
} finally {
  const jsonPath = path.join(outDir, `deployed-e2e-${runId}.json`);
  const mdPath = path.join(outDir, `deployed-e2e-${runId}.md`);
  await fs.writeFile(jsonPath, JSON.stringify(report, null, 2));
  const lines = [
    `# uduXPass Deployed Lifecycle E2E ${runId}`,
    "",
    `Status: **${report.status || "unknown"}**`,
    "",
    "## Checks",
    "",
    ...report.checks.map((check) => `- **${check.status.toUpperCase()}** ${check.name}`),
    "",
  ];
  if (report.error) {
    lines.push("## Error", "", "```json", JSON.stringify(report.error, null, 2), "```", "");
  }
  await fs.writeFile(mdPath, lines.join("\n"));
  console.log(`Report JSON: ${jsonPath}`);
  console.log(`Report MD:   ${mdPath}`);
}
