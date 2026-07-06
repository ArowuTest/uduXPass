// Smoke test: the app boots into the tab shell and shows the primary tabs.
// The data providers are overridden with static values so the test doesn't hit
// the network (which would leave pending dio timers after teardown).
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:google_fonts/google_fonts.dart';

import 'package:uduxpass_mobile/api/models.dart';
import 'package:uduxpass_mobile/features/events/events_providers.dart';
import 'package:uduxpass_mobile/main.dart';

void main() {
  setUpAll(() {
    GoogleFonts.config.allowRuntimeFetching = false;
  });

  testWidgets('app boots and shows the bottom navigation', (tester) async {
    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          eventsProvider.overrideWith((ref) async => <Event>[]),
          rawEventsProvider.overrideWith((ref) async => <Event>[]),
          categoriesProvider.overrideWith((ref) async => <String, String>{}),
        ],
        child: const UduxPassApp(),
      ),
    );
    // The branded launch splash shows first; pump past its timer to reach
    // the router-driven tab shell underneath.
    await tester.pump(const Duration(milliseconds: 1500));

    // The three primary tabs render in the bottom navigation shell.
    expect(find.text('Discover'), findsOneWidget);
    expect(find.text('My Tickets'), findsOneWidget);
    expect(find.text('Profile'), findsOneWidget);
  });
}
