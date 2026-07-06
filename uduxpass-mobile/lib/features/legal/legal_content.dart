/// Content for the legal/informational pages, transcribed verbatim from
/// uduxpass-web's InfoPage-based routes (about/contact/help/terms/privacy/
/// refunds/cookies) so the mobile app doesn't fabricate policy text.
library;

/// An inline link within a paragraph, e.g. an email or external URL.
class Link {
  const Link(this.label, this.url);
  final String label;
  final String url;
}

/// A paragraph is a sequence of plain [String]s and [Link]s.
typedef Para = List<Object>;

sealed class Block {}

class Heading implements Block {
  const Heading(this.text);
  final String text;
}

class Paragraph implements Block {
  const Paragraph(this.parts);
  final Para parts;
}

class BulletList implements Block {
  const BulletList(this.items);
  final List<Para> items;
}

class LegalPage {
  const LegalPage({
    required this.title,
    required this.intro,
    this.updated,
    required this.blocks,
  });
  final String title;
  final String intro;
  final String? updated;
  final List<Block> blocks;
}

const _support = Link('support@uduxpass.com', 'mailto:support@uduxpass.com');
const _partners = Link('partners@uduxpass.com', 'mailto:partners@uduxpass.com');

const aboutPage = LegalPage(
  title: 'About uduXPass',
  intro:
      "Africa's premier event ticketing platform — built mobile-first for the way the continent buys and attends live events.",
  blocks: [
    Paragraph([
      'uduXPass makes it simple to discover concerts, festivals, comedy nights and live shows '
          'across Africa, and to buy tickets in seconds. Every ticket is delivered instantly as a '
          'secure, fraud-proof QR code that scans once at the gate.',
    ]),
    Heading('What we do'),
    BulletList([
      ['Instant QR ticket delivery the moment payment is confirmed.'],
      ['Flexible payments — MTN MoMo, Paystack, and major cards.'],
      ['Organiser-defined tiers: GA, VIP, VVIP and table packages.'],
      ['Livestream access for select events via uduXConcerts.'],
    ]),
    Heading('Our mission'),
    Paragraph([
      'To give fans a trustworthy, fast way to access the events they love — and give organisers '
          'the tools to sell out with confidence and zero overselling.',
    ]),
    Paragraph(['Questions or partnership enquiries? Reach us at ', _support, '.']),
  ],
);

const contactPage = LegalPage(
  title: 'Contact Us',
  intro: "We're here to help with bookings, tickets, payments and anything else.",
  blocks: [
    Heading('Support'),
    Paragraph([
      'Email ',
      _support,
      ' and our team will get back to you. Please include your order reference if your message '
          'is about a purchase.',
    ]),
    Heading('For organisers'),
    Paragraph(['Want to sell tickets to your event on uduXPass? Write to ', _partners, '.']),
    Heading('Follow us'),
    BulletList([
      [Link('Instagram', 'https://instagram.com/uduxpass')],
      [Link('X (Twitter)', 'https://twitter.com/uduxpass')],
      [Link('YouTube', 'https://youtube.com/uduxpass')],
    ]),
  ],
);

const helpPage = LegalPage(
  title: 'Help Center',
  intro: 'Quick answers to the most common questions. Still stuck? Email support@uduxpass.com.',
  blocks: [
    Heading('Where is my ticket?'),
    Paragraph([
      'Your QR ticket is emailed to you the moment payment is confirmed, and is always available '
          'in your account under My Tickets. If you don’t see it, check your spam folder, then '
          'contact support.',
    ]),
    Heading('What payment methods can I use?'),
    Paragraph(['MTN MoMo, Paystack, and major debit/credit cards.']),
    Heading('My payment was deducted but I didn’t get a ticket'),
    Paragraph([
      'Payments are verified automatically. If a charge succeeded but no ticket arrived within a '
          'few minutes, email ',
      _support,
      ' with your payment reference and we’ll resolve it.',
    ]),
    Heading('Can I get a refund?'),
    Paragraph(['See our Refund Policy (in this app, under Profile) for details.']),
    Heading('How does entry work?'),
    Paragraph([
      'Present the QR code on your ticket at the gate. Each code is unique and scans once — '
          'don’t share screenshots of your ticket with anyone.',
    ]),
  ],
);

const termsPage = LegalPage(
  title: 'Terms of Service',
  intro: 'The terms that govern your use of uduXPass.',
  updated: 'June 2026',
  blocks: [
    Paragraph([
      'By creating an account or buying a ticket on uduXPass, you agree to these terms. Please '
          'read them carefully. For any questions, contact ',
      _support,
      '.',
    ]),
    Heading('1. Tickets & entry'),
    Paragraph([
      'A ticket is a revocable licence to attend the specified event. Each ticket carries a '
          'unique QR code that is valid for a single entry. Reproducing, reselling above face '
          'value, or sharing a ticket may result in it being voided without refund.',
    ]),
    Heading('2. Purchases & payment'),
    Paragraph([
      'All prices are shown inclusive of any applicable booking fee before you confirm payment. '
          'Orders are only confirmed once payment is verified. We reserve the right to cancel '
          'orders suspected of fraud.',
    ]),
    Heading('3. Cancellations & changes'),
    Paragraph([
      'Events may be rescheduled or cancelled by the organiser. Where an event is cancelled, '
          'refunds are handled per our Refund Policy.',
    ]),
    Heading('4. Acceptable use'),
    Paragraph([
      'You agree not to misuse the platform, attempt to bypass security, or interfere with other '
          'users. Accounts found in breach may be suspended.',
    ]),
    Heading('5. Liability'),
    Paragraph([
      'uduXPass is a ticketing platform and is not the organiser of the events listed. The '
          'organiser is responsible for the event itself. To the extent permitted by law, our '
          'liability is limited to the value of the affected ticket(s).',
    ]),
    Heading('6. Changes to these terms'),
    Paragraph([
      'We may update these terms from time to time. Continued use of the platform after changes '
          'take effect constitutes acceptance of the revised terms.',
    ]),
  ],
);

const privacyPage = LegalPage(
  title: 'Privacy Policy',
  intro: 'How we collect, use and protect your personal information.',
  updated: 'June 2026',
  blocks: [
    Paragraph([
      'This policy explains what data uduXPass collects and how we use it. Questions can be sent '
          'to ',
      _support,
      '.',
    ]),
    Heading('Information we collect'),
    BulletList([
      ['Account details you provide — name, email and/or phone number.'],
      ['Order and ticket information needed to fulfil your purchase.'],
      ['Payment confirmations from our payment partners (we do not store full card details).'],
      ['Basic technical data such as device and usage information to keep the service secure.'],
    ]),
    Heading('How we use it'),
    BulletList([
      ['To process orders and deliver your tickets.'],
      ['To verify entry at events and prevent fraud.'],
      ['To provide support and send essential service messages.'],
    ]),
    Heading('Sharing'),
    Paragraph([
      'We share data only as needed to deliver the service — for example with payment processors '
          'and the organiser of an event you purchase from. We do not sell your personal data.',
    ]),
    Heading('Your rights'),
    Paragraph([
      'You may request access to, correction of, or deletion of your personal data by contacting '
          'support. We retain data only as long as necessary for the purposes above or as required '
          'by law.',
    ]),
    Heading('Security'),
    Paragraph([
      'Tickets are cryptographically signed and payment data is handled by PCI-compliant '
          'partners. We apply industry-standard safeguards to protect your information.',
    ]),
  ],
);

const refundsPage = LegalPage(
  title: 'Refund Policy',
  intro: 'When and how refunds are issued for uduXPass tickets.',
  updated: 'June 2026',
  blocks: [
    Heading('Cancelled events'),
    Paragraph([
      'If an event is cancelled by the organiser, you are entitled to a refund of the ticket '
          'price. Refunds are issued to the original payment method. Booking fees may be '
          'non-refundable except where required by law.',
    ]),
    Heading('Rescheduled events'),
    Paragraph([
      'If an event is rescheduled, your ticket remains valid for the new date. If you cannot '
          'attend the new date, contact support before the event to discuss options.',
    ]),
    Heading('Change of mind'),
    Paragraph([
      'Because tickets grant access to a specific event, all sales are final unless the event is '
          'cancelled or otherwise stated by the organiser.',
    ]),
    Heading('How to request a refund'),
    Paragraph([
      'Email ',
      _support,
      ' with your order reference. Approved refunds are typically processed within 5–10 '
          'business days, depending on your payment provider.',
    ]),
  ],
);

const cookiesPage = LegalPage(
  title: 'Cookie Policy',
  intro: 'How uduXPass uses cookies and similar technologies.',
  updated: 'June 2026',
  blocks: [
    Paragraph([
      'uduXPass uses a small number of cookies and similar technologies to make the platform '
          'work and to keep it secure.',
    ]),
    Heading('Essential cookies'),
    Paragraph([
      'Required for core functionality such as keeping you signed in and protecting your session '
          'and checkout. The platform cannot function correctly without these.',
    ]),
    Heading('Analytics'),
    Paragraph([
      'We may use privacy-respecting analytics to understand how the platform is used so we can '
          'improve it. These do not identify you personally.',
    ]),
    Heading('Managing cookies'),
    Paragraph([
      'You can control or delete cookies through your browser settings. Disabling essential '
          'cookies may prevent sign-in and checkout from working. Questions? Contact ',
      _support,
      '.',
    ]),
  ],
);
