import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_inappwebview/flutter_inappwebview.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:go_router/go_router.dart';
import 'package:uduxpass_mobile/api/api_client.dart';
import 'package:uduxpass_mobile/api/models.dart';
import 'package:uduxpass_mobile/auth/auth_controller.dart';
import 'package:uduxpass_mobile/features/checkout/payment_screen.dart';

class _WebPlatform extends InAppWebViewPlatform {
  @override
  PlatformInAppWebViewWidget createPlatformInAppWebViewWidget(
    PlatformInAppWebViewWidgetCreationParams params,
  ) => _WebView(params);
}

class _WebView extends PlatformInAppWebViewWidget {
  _WebView(super.params) : super.implementation();

  @override
  Widget build(BuildContext context) => const SizedBox.shrink();

  @override
  T controllerFromPlatform<T>(PlatformInAppWebViewController controller) =>
      throw UnsupportedError('No platform channel in this test');

  @override
  void dispose() {}
}

class _Payments extends Fake implements ApiClient {
  final ids = <String>[];
  final requests = <Completer<PaymentVerify>>[];

  @override
  Future<PaymentVerify> verifyPayment(String idOrReference) {
    ids.add(idOrReference);
    final request = Completer<PaymentVerify>();
    requests.add(request);
    return request.future;
  }
}

const _paid = PaymentVerify(
  status: 'completed',
  orderStatus: 'paid',
  orderId: 'order',
);

Future<_Payments> _open(
  WidgetTester tester, {
  String? url,
  String method = 'paystack',
}) async {
  final api = _Payments();
  final router = GoRouter(
    routes: [
      GoRoute(
        path: '/',
        builder: (_, state) => PaymentScreen(
          method: method,
          paymentUrl: url,
          orderId: 'order',
          paymentId: 'payment',
        ),
      ),
      GoRoute(
        path: '/order-confirmed',
        builder: (_, state) =>
            Text('Confirmed ${state.uri.queryParameters['orderId']}'),
      ),
    ],
  );
  addTearDown(router.dispose);
  await tester.pumpWidget(
    ProviderScope(
      overrides: [apiProvider.overrideWithValue(api)],
      child: MaterialApp.router(routerConfig: router),
    ),
  );
  await tester.pump();
  return api;
}

void main() {
  setUpAll(() => InAppWebViewPlatform.instance = _WebPlatform());

  testWidgets(
    'closing Paystack twice verifies immediately and never overlaps',
    (tester) async {
      final api = await _open(tester, url: 'https://checkout.example.test/pay');
      expect(api.requests, isEmpty);
      final close = tester
          .widget<IconButton>(find.widgetWithIcon(IconButton, Icons.close))
          .onPressed!;
      close();
      close();
      expect(api.requests, hasLength(1));
      await tester.pump(const Duration(seconds: 9));
      expect(api.requests, hasLength(1));
      api.requests.single.complete(
        const PaymentVerify(
          status: 'pending',
          orderStatus: 'pending',
          orderId: 'order',
        ),
      );
      await tester.pump();
      await tester.pump(const Duration(seconds: 3));
      expect(api.requests, hasLength(2));
      expect(api.ids, ['payment', 'payment']);
      api.requests.last.complete(_paid);
      await tester.pumpAndSettle();
      expect(find.text('Confirmed order'), findsOneWidget);
      await tester.pump(const Duration(minutes: 3));
      expect(api.requests, hasLength(2));
    },
  );

  testWidgets(
    'Paystack without a URL checks status and retries transient errors',
    (tester) async {
      final api = await _open(tester);
      api.requests.single.completeError(ApiException('network timeout'));
      await tester.pump();
      await tester.pump(const Duration(seconds: 3));
      expect(api.requests, hasLength(2));
      api.requests.last.complete(_paid);
      await tester.pumpAndSettle();
      expect(find.text('Confirmed order'), findsOneWidget);
    },
  );

  for (final result in const [
    PaymentVerify(status: 'completed', orderStatus: 'paid', orderId: 'other'),
    PaymentVerify(status: 'completed', orderStatus: 'paid'),
    PaymentVerify(
      status: 'completed',
      orderStatus: 'paid',
      orderId: 'order',
      resolutionRequired: true,
    ),
  ]) {
    testWidgets('blocks unsafe success for order ${result.orderId}', (
      tester,
    ) async {
      final api = await _open(tester, method: 'momo');
      api.requests.single.complete(result);
      await tester.pumpAndSettle();
      expect(find.textContaining('Do not pay again'), findsOneWidget);
      await tester.pump(const Duration(minutes: 3));
      expect(api.requests, hasLength(1));
      expect(find.text('Confirmed order'), findsNothing);
    });
  }

  testWidgets('timeout ignores a late successful response', (tester) async {
    final api = await _open(tester, method: 'momo');
    await tester.pump(const Duration(minutes: 2));
    api.requests.single.complete(_paid);
    await tester.pumpAndSettle();
    expect(find.textContaining('still unconfirmed'), findsOneWidget);
    expect(find.text('Confirmed order'), findsNothing);
  });

  testWidgets('leaving the screen prevents late navigation or retries', (
    tester,
  ) async {
    final api = await _open(tester);
    await tester.pumpWidget(const SizedBox.shrink());
    api.requests.single.complete(_paid);
    await tester.pump(const Duration(minutes: 3));
    expect(api.requests, hasLength(1));
    expect(tester.takeException(), isNull);
  });

  test('a payment alone or an order alone cannot prove confirmation', () {
    expect(
      const PaymentVerify(status: 'completed', orderStatus: 'expired').isPaid,
      isFalse,
    );
    expect(
      const PaymentVerify(status: 'pending', orderStatus: 'paid').isPaid,
      isFalse,
    );
    expect(
      const PaymentVerify(status: 'completed', orderStatus: 'confirmed').isPaid,
      isTrue,
    );
  });
}
