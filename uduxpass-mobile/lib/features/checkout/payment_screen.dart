import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_inappwebview/flutter_inappwebview.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import '../../theme/icons.dart';

import '../../api/models.dart';
import '../../auth/auth_controller.dart';
import '../../theme/app_theme.dart';
import '../../widgets/brand_button.dart';
import '../../widgets/spinner.dart';

/// Drives the two payment paths:
///  - Paystack: load [paymentUrl] in an in-app WebView; when it redirects to
///    the callback (our app URL / a Paystack success sentinel), close it and
///    verify server-side.
///  - MoMo: no URL — show "approve on your phone" and poll verify.
///
/// Both converge on GET /v1/payments/:id/verify, which is authoritative.
class PaymentScreen extends ConsumerStatefulWidget {
  const PaymentScreen({
    super.key,
    required this.paymentId,
    required this.orderId,
    required this.method,
    this.paymentUrl,
  });

  final String paymentId;
  final String orderId;
  final String method;
  final String? paymentUrl;

  @override
  ConsumerState<PaymentScreen> createState() => _PaymentScreenState();
}

class _PaymentScreenState extends ConsumerState<PaymentScreen> {
  Timer? _retry;
  Timer? _deadline;
  bool _webviewClosed = false;
  bool _finished = false;
  String? _error;

  bool get _isPaystack => widget.method == 'paystack';
  bool get _showWebView =>
      _isPaystack && !_webviewClosed && (widget.paymentUrl?.trim().isNotEmpty ?? false);

  @override
  void initState() {
    super.initState();
    if (widget.orderId.trim().isEmpty || widget.paymentId.trim().isEmpty) {
      _error = 'Unable to identify this payment. Check My Tickets > Orders before paying again.';
    } else if (!_showWebView) {
      _startVerification();
    }
  }

  void _stopVerification() {
    _finished = true;
    _retry?.cancel();
    _deadline?.cancel();
  }

  @override
  void dispose() {
    _stopVerification();
    super.dispose();
  }

  /// Recognizes the point at which Paystack has handed control back — either a
  /// redirect to our configured callback origin, or Paystack's own
  /// success/close markers. Verification is server-side regardless, so a false
  /// positive just triggers an early (harmless) verify.
  bool _isReturnUrl(String url) {
    final u = url.toLowerCase();
    return u.contains('/orders/') ||
        u.contains('/payment/callback') ||
        u.contains('uduxpass') && u.contains('callback') ||
        u.contains('trxref=') ||
        u.contains('reference=') && u.contains('status=');
  }

  void _onWebviewReturn() {
    if (!mounted || _webviewClosed || _finished) return;
    setState(() => _webviewClosed = true);
    _startVerification();
  }

  // Both providers use one verification loop. A retry is scheduled only
  // after the previous request finishes, even on a slow connection.
  void _startVerification() {
    if (_deadline != null || _finished) return;
    _deadline = Timer(const Duration(minutes: 2), () {
      _fail('Payment is still unconfirmed. Check My Tickets > Orders. Do not pay again.');
    });
    _verifyOnce();
  }

  void _fail(String message) {
    _stopVerification();
    setState(() => _error = message);
  }

  Future<void> _verifyOnce() async {
    if (_finished || !mounted) return;
    PaymentVerify? result;
    try {
      result = await ref.read(apiProvider).verifyPayment(widget.paymentId);
    } on Exception {
      // The server may still have received the payment. Retry until timeout.
    }
    if (!mounted || _finished) return;

    if (result != null) {
      if (result.orderId != widget.orderId || result.resolutionRequired) {
        _fail('Payment requires investigation. Contact support with your order reference. Do not pay again.');
        return;
      }
      if (result.isPaid) {
        _stopVerification();
        context.pushReplacement(Uri(
          path: '/order-confirmed',
          queryParameters: {'orderId': widget.orderId},
        ).toString());
        return;
      }
      if (result.isTerminalFailure) {
        _fail('Payment was not completed. Check My Tickets > Orders before trying again.');
        return;
      }
    }
    _retry = Timer(const Duration(seconds: 3), _verifyOnce);
  }

  @override
  Widget build(BuildContext context) {
    final c = context.colors;

    if (_error != null) {
      return Scaffold(
        appBar: AppBar(title: const Text('Payment')),
        body: Padding(
          padding: const EdgeInsets.all(24),
          child: Column(
            mainAxisAlignment: MainAxisAlignment.center,
            children: [
              Icon(AppIcons.alertCircle, color: c.warning, size: 44),
              const SizedBox(height: 14),
              Text(_error!,
                  textAlign: TextAlign.center,
                  style: TextStyle(color: c.textSecondary)),
              const SizedBox(height: 22),
              BrandButton(
                label: 'Check My Tickets',
                onPressed: () => context.go('/tickets'),
              ),
              const SizedBox(height: 10),
              BrandButton(
                label: 'Back to events',
                variant: BrandButtonVariant.outline,
                onPressed: () => context.go('/'),
              ),
            ],
          ),
        ),
      );
    }

    // ── Paystack WebView ────────────────────────────────────────────────
    if (_showWebView) {
      return Scaffold(
        appBar: AppBar(
          title: const Text('Secure payment'),
          leading: IconButton(
            icon: const Icon(Icons.close),
            onPressed: _onWebviewReturn, // treat manual close as "check status"
          ),
        ),
        body: InAppWebView(
          initialUrlRequest:
              URLRequest(url: WebUri(widget.paymentUrl!)),
          shouldOverrideUrlLoading: (controller, action) async {
            final url = action.request.url?.toString() ?? '';
            if (_isReturnUrl(url)) {
              _onWebviewReturn();
              return NavigationActionPolicy.CANCEL;
            }
            return NavigationActionPolicy.ALLOW;
          },
          onLoadStop: (controller, url) {
            final u = url?.toString() ?? '';
            if (_isReturnUrl(u)) _onWebviewReturn();
          },
        ),
      );
    }

    // ── MoMo prompt / verifying ─────────────────────────────────────────
    return Scaffold(
      appBar: AppBar(title: const Text('Confirming payment')),
      body: Center(
        child: Padding(
          padding: const EdgeInsets.all(28),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              const Spinner(size: 34),
              const SizedBox(height: 24),
              Text(
                _isPaystack
                    ? 'Confirming your payment…'
                    : 'Check your phone',
                style: TextStyle(
                    color: c.textPrimary,
                    fontSize: 18,
                    fontWeight: FontWeight.w700),
              ),
              const SizedBox(height: 8),
              Text(
                _isPaystack
                    ? 'This only takes a moment.'
                    : 'Approve the MoMo prompt on your phone to complete the purchase. We’ll confirm automatically.',
                textAlign: TextAlign.center,
                style: TextStyle(color: c.textSecondary),
              ),
            ],
          ),
        ),
      ),
    );
  }
}
