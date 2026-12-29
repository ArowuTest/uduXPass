import 'package:flutter/material.dart';
import 'package:go_router/go_router.dart';
import 'theme/icons.dart';

import 'features/auth/login_screen.dart';
import 'features/auth/otp_screen.dart';
import 'features/checkout/checkout_screen.dart';
import 'features/checkout/confirmation_screen.dart';
import 'features/checkout/payment_screen.dart';
import 'features/events/event_detail_screen.dart';
import 'features/events/events_screen.dart';
import 'features/legal/legal_content.dart';
import 'features/legal/legal_page_screen.dart';
import 'features/profile/profile_screen.dart';
import 'features/tickets/ticket_detail_screen.dart';
import 'features/tickets/tickets_screen.dart';
import 'theme/app_theme.dart';

/// App router: a bottom-tab StatefulShellRoute for the three primary tabs
/// (Discover / Tickets / Profile), with auth + transactional screens pushed
/// above the shell.
GoRouter buildRouter() {
  return GoRouter(
    initialLocation: '/',
    routes: [
      StatefulShellRoute.indexedStack(
        builder: (context, state, shell) => _ScaffoldWithNav(shell: shell),
        branches: [
          StatefulShellBranch(routes: [
            GoRoute(
                path: '/', builder: (_, _) => const EventsScreen()),
          ]),
          StatefulShellBranch(routes: [
            GoRoute(
                path: '/tickets',
                builder: (_, _) => const TicketsScreen()),
          ]),
          StatefulShellBranch(routes: [
            GoRoute(
                path: '/profile',
                builder: (_, _) => const ProfileScreen()),
          ]),
        ],
      ),

      // ── Pushed routes (above the tab shell) ──────────────────────────
      GoRoute(
        path: '/event/:idOrSlug',
        builder: (_, s) =>
            EventDetailScreen(idOrSlug: s.pathParameters['idOrSlug']!),
      ),
      GoRoute(
        path: '/login',
        builder: (_, s) =>
            LoginScreen(redirect: s.uri.queryParameters['redirect']),
      ),
      GoRoute(
        path: '/otp',
        builder: (_, s) => OtpScreen(
          phone: s.uri.queryParameters['phone'] ?? '',
          redirect: s.uri.queryParameters['redirect'],
        ),
      ),
      GoRoute(
        path: '/checkout',
        builder: (_, s) => CheckoutScreen(
            resumeOrderId: s.uri.queryParameters['resumeOrderId'],
            recover: s.uri.queryParameters['recover'] == '1'),
      ),
      GoRoute(
        path: '/pay',
        builder: (_, s) => PaymentScreen(
          paymentId: s.uri.queryParameters['paymentId'] ?? '',
          orderId: s.uri.queryParameters['orderId'] ?? '',
          method: s.uri.queryParameters['method'] ?? 'paystack',
          paymentUrl: s.uri.queryParameters['url'],
        ),
      ),
      GoRoute(
        path: '/order-confirmed',
        builder: (_, s) => ConfirmationScreen(
            orderId: s.uri.queryParameters['orderId'] ?? ''),
      ),
      GoRoute(
        path: '/ticket/:id',
        builder: (_, s) =>
            TicketDetailScreen(ticketId: s.pathParameters['id']!),
      ),

      // ── Static/legal pages (Profile → About/Contact/Help/Terms/etc.) ──
      GoRoute(
          path: '/legal/about',
          builder: (_, _) => const LegalPageScreen(page: aboutPage)),
      GoRoute(
          path: '/legal/contact',
          builder: (_, _) => const LegalPageScreen(page: contactPage)),
      GoRoute(
          path: '/legal/help',
          builder: (_, _) => const LegalPageScreen(page: helpPage)),
      GoRoute(
          path: '/legal/terms',
          builder: (_, _) => const LegalPageScreen(page: termsPage)),
      GoRoute(
          path: '/legal/privacy',
          builder: (_, _) => const LegalPageScreen(page: privacyPage)),
      GoRoute(
          path: '/legal/refunds',
          builder: (_, _) => const LegalPageScreen(page: refundsPage)),
      GoRoute(
          path: '/legal/cookies',
          builder: (_, _) => const LegalPageScreen(page: cookiesPage)),
    ],
  );
}

class _ScaffoldWithNav extends StatelessWidget {
  const _ScaffoldWithNav({required this.shell});
  final StatefulNavigationShell shell;

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    return Scaffold(
      body: shell,
      bottomNavigationBar: NavigationBar(
        backgroundColor: c.overlay,
        indicatorColor: c.brand.withValues(alpha: 0.16),
        selectedIndex: shell.currentIndex,
        onDestinationSelected: (i) => shell.goBranch(
          i,
          initialLocation: i == shell.currentIndex,
        ),
        destinations: const [
          NavigationDestination(
              icon: Icon(AppIcons.compass), label: 'Discover'),
          NavigationDestination(
              icon: Icon(AppIcons.ticket), label: 'My Tickets'),
          NavigationDestination(
              icon: Icon(AppIcons.user), label: 'Profile'),
        ],
      ),
    );
  }
}
