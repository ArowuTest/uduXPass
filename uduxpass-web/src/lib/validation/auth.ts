import { z } from "zod";

const email = z.string().trim().email("Enter a valid email address").max(254);
const password = z.string().min(8, "Password must be at least 8 characters").max(128, "Password is too long");

export const loginSchema = z.object({ email, password });

export const registrationSchema = z.object({
  first_name: z.string().trim().min(1, "First name is required").max(100),
  last_name: z.string().trim().min(1, "Last name is required").max(100),
  email,
  password: password.regex(/[!@#$%^&*(),.?":{}|<>]/, "Password must contain at least one special character"),
  confirm: z.string(),
}).refine(value => value.password === value.confirm, {
  message: "Passwords do not match",
  path: ["confirm"],
});

export const passwordChangeSchema = z.object({
  currentPassword: password,
  newPassword: password.regex(/[!@#$%^&*(),.?":{}|<>]/, "New password must contain at least one special character"),
  confirmPassword: z.string(),
}).refine(value => value.newPassword === value.confirmPassword, {
  message: "Passwords do not match",
  path: ["confirmPassword"],
});

export function firstValidationError(result: z.ZodSafeParseResult<unknown>): string | null {
  return result.success ? null : (result.error.issues[0]?.message ?? "Check the form and try again");
}
