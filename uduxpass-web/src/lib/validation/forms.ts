import { z } from "zod";

const requiredText = (label: string, max: number) => z.string().trim().min(1, `${label} is required`).max(max);
const optionalText = (max: number) => z.string().trim().max(max);
const optionalURL = z.string().trim().max(2048).refine(value => !value || /^https?:\/\//i.test(value), "Enter a valid HTTP(S) URL");
const password = z.string().min(8, "Password must be at least 8 characters").max(128);

export const adminLoginSchema = z.object({ email: z.string().trim().email().max(254), password, totp: z.string().regex(/^\d{6}$/).optional() });
export const otpSchema = z.string().regex(/^\d{6}$/, "Enter the 6-digit verification code");
export const nigeriaPhoneSchema = z.string().regex(/^234\d{10}$/, "Enter a valid Nigerian phone number");

export const scannerCreateSchema = z.object({
  username: z.string().trim().min(3).max(100).regex(/^[a-zA-Z0-9_.-]+$/, "Username is invalid"),
  password, name: requiredText("Name", 200), email: z.string().trim().email().max(254),
  role: z.enum(["scanner_operator", "lead_scanner", "scanner_supervisor"]),
});
export const scannerEditSchema = scannerCreateSchema.omit({ password: true, username: true });

export const adminUserCreateSchema = z.object({
  firstName: requiredText("First name", 100), lastName: requiredText("Last name", 100),
  email: z.string().trim().email().max(254),
  role: z.enum(["super_admin", "admin", "event_manager", "support", "analyst"]),
  password,
});

export const organizerCreateSchema = z.object({
  name: requiredText("Name", 200), slug: z.string().trim().min(2).max(100).regex(/^[a-z0-9]+(?:-[a-z0-9]+)*$/, "Slug is invalid"),
  email: z.string().trim().email().max(254), password, confirmPassword: z.string(),
  phone: optionalText(32), website: optionalURL, description: optionalText(5000),
}).refine(value => value.password === value.confirmPassword, { message: "Passwords do not match", path: ["confirmPassword"] });

export const organizerEditSchema = z.object({
  name: requiredText("Name", 200), email: z.string().trim().email().max(254), phone: optionalText(32),
  website: optionalURL, description: optionalText(5000),
});

export const passwordResetSchema = z.object({ password, confirmPassword: z.string() })
  .refine(value => value.password === value.confirmPassword, { message: "Passwords do not match", path: ["confirmPassword"] });

export const eventDraftSchema = z.object({
  name: requiredText("Event name", 200), description: optionalText(20_000),
  eventDate: z.string().min(1, "Event date is required"), eventEndDate: z.string(),
  venueName: requiredText("Venue name", 200), venueAddress: requiredText("Venue address", 500),
  venueCity: requiredText("Venue city", 100), venueState: optionalText(100), venueCountry: requiredText("Venue country", 100),
  venueCapacity: z.string().refine(value => !value || (/^\d+$/.test(value) && Number(value) <= 1_000_000), "Venue capacity is invalid"),
  eventImageUrl: optionalURL, promoVideoUrl: optionalURL,
}).refine(value => !value.eventEndDate || new Date(value.eventEndDate) >= new Date(value.eventDate), {
  message: "Event end must not be before its start", path: ["eventEndDate"],
});

export const ticketTierSchema = z.object({
  name: requiredText("Tier name", 100), price: z.coerce.number().positive().max(100_000_000),
  quantity: z.coerce.number().int().positive().max(1_000_000), maxPerOrder: z.coerce.number().int().positive().max(100),
});

export const compAllocationSchema = z.object({
  eventId: z.string().uuid(), tierId: z.string().uuid(),
  phoneNumbers: z.array(z.string().regex(/^234\d{10}$/, "Phone numbers must use 234 international format")).min(1).max(100),
  note: optionalText(500),
});

export const profileNameSchema = z.object({ firstName: requiredText("First name", 100), lastName: requiredText("Last name", 100) });

export const adminEventUpdateSchema = z.object({
  name: requiredText("Event name", 200), description: optionalText(20_000), eventDate: z.string().min(1), eventEndDate: z.string(),
  venueName: requiredText("Venue name", 200), venueCity: requiredText("Venue city", 100), venueAddress: requiredText("Venue address", 500),
  capacity: z.string().refine(value => !value || (/^\d+$/.test(value) && Number(value) <= 1_000_000), "Capacity is invalid"),
  imageUrl: optionalURL, promoVideoUrl: optionalURL,
}).refine(value => !value.eventEndDate || new Date(value.eventEndDate) >= new Date(value.eventDate), {
  message: "Event end must not be before its start", path: ["eventEndDate"],
});

export const livestreamSchema = z.object({ hasLivestream: z.boolean(), livestreamUrl: optionalURL })
  .refine(value => !value.hasLivestream || !!value.livestreamUrl, { message: "Livestream URL is required", path: ["livestreamUrl"] });
export const discountSchema = z.object({ enabled: z.boolean(), percent: z.coerce.number().min(0).max(100) });
