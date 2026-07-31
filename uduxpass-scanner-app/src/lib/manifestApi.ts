import api from './api';

export interface ManifestTicket {
  ticket_id: string;
  serial_number: string;
  status: string;
}

export interface ManifestPage {
  event_id: string;
  public_key_pem: string;
  tickets: ManifestTicket[];
  generated_at: string;
  page: number;
  limit: number;
  total: number;
  total_pages: number;
  has_next: boolean;
}

const DEFAULT_PAGE_SIZE = 2000;

/** Fetch one bounded page of the offline manifest. */
export async function getEventManifestPage(
  eventId: string,
  page: number,
  limit = DEFAULT_PAGE_SIZE,
): Promise<ManifestPage> {
  const response = await api.get(`/v1/scanner/events/${eventId}/manifest`, {
    params: { page, limit },
  });
  const data = response.data?.data;
  if (!data || data.event_id !== eventId || !Array.isArray(data.tickets)) {
    throw new Error('Invalid manifest response');
  }
  return {
    event_id: data.event_id,
    public_key_pem: String(data.public_key_pem || ''),
    tickets: data.tickets,
    generated_at: String(data.generated_at || ''),
    page: Number(data.page || page),
    limit: Number(data.limit || limit),
    total: Number(data.total || 0),
    total_pages: Math.max(1, Number(data.total_pages || 1)),
    has_next: Boolean(data.has_next),
  };
}
