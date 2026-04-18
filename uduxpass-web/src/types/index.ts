/** Central type definitions — mirrors Go backend DTOs */

export interface User {
  id:                string;
  first_name:        string;
  last_name:         string;
  email:             string;
  phone?:            string;
  is_email_verified: boolean;
  is_active:         boolean;
  created_at:        string;
}

export interface TicketTier {
  id:           string;
  name:         string;
  description?: string;
  price:        number;
  currency:     string;
  capacity:     number;
  sold_count:   number;
  held_count:   number;
  available:    number;
  max_purchase: number;
  min_purchase: number;
  is_active:    boolean;
  sort_order:   number;
}

export interface Event {
  id:            string;
  name:          string;
  slug:          string;
  description?:  string;
  venue:         string;
  city:          string;
  country:       string;
  starts_at:     string;
  ends_at?:      string;
  status:        "draft" | "published" | "cancelled" | "completed";
  cover_image_url?: string;
  currency:      string;
  tiers:         TicketTier[];
}

export interface OrderLineItem {
  id:              string;
  ticket_tier_id:  string;
  tier_name:       string;
  quantity:        number;
  unit_price:      number;
  subtotal:        number;
}

export interface Order {
  id:              string;
  code:            string;
  event_id:        string;
  event_name:      string;
  event_date:      string;
  event_venue:     string;
  status:          "pending" | "paid" | "cancelled" | "expired";
  total_amount:    number;
  currency:        string;
  payment_method?: string;
  paid_at?:        string;
  expires_at:      string;
  line_items:      OrderLineItem[];
}

export interface Ticket {
  id:              string;
  serial_number:   string;
  qr_token:        string;
  status:          "active" | "redeemed" | "cancelled" | "void";
  tier_name:       string;
  price:           number;
  currency:        string;
  event_name:      string;
  event_date:      string;
  event_venue:     string;
  holder_name?:    string;
  redeemed_at?:    string;
  order_id:        string;
}

export interface PaymentInitResponse {
  checkout_url?: string;     // Paystack redirect
  ussd_code?:    string;     // MoMo USSD
  order_id:      string;
  payment_id:    string;
}

export interface APIResponse<T> {
  success:   boolean;
  message?:  string;
  data:      T;
  errors?:   Record<string, string>;
  request_id?: string;
}

export interface PaginatedResponse<T> {
  data:       T[];
  pagination: {
    page:        number;
    per_page:    number;
    total:       number;
    total_pages: number;
  };
}
