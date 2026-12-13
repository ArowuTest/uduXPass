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
  Timer? _poll;
  bool _verifying = false;
  bool _webviewClosed = false;
  String? _error;
  int _pollCount = 0;

  bool get _isPaystack => widget.method == 'paystack';

  @override
  void initState() {
    super.initState();
    if (!_isPaystack) {
      _startPolling(); // MoMo: poll immediately.
    }
  }

  @override
  void dispose() {
    _poll?.cancel();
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

  void _startPolling() {
    _poll?.cancel();
    _verifyOnce();
    _poll = Timer.periodic(const Duration(seconds: 3), (_) {
      _pollCount++;
      // Give up gracefully after ~2 minutes of polling.
      if (_pollCount > 40) {
        _poll?.cancel();
        if (mounted) {
          setState(() => _error =
              'We haven’t received confirmation yet. If you completed payment, your tickets will appear shortly — check My Tickets.');
        }
        return;
      }
      _verifyOnce();
    });
  }

  Future<void> _verifyOnce() async {
    if (_verifying) return;
    _verifying = true;
    try {
      final api = ref.read(apiProvider);
      final PaymentVerify v = await api.verifyPayment(widget.paymentId);
      if (!mounted) return;
      if (v.resolutionRequired) {
        _poll?.cancel();
        setState(() => _error = 'Payment requires investigation. Contact support with your order reference. Do not pay again.');
      } else if (v.isPaid) {
        _poll?.cancel();
        context.pushReplacement('/order-confirmed?orderId=${widget.orderId}');
      } else if (v.isTerminalFailure) {
        _poll?.cancel();
        setState(() => _error =
            'Payment was not completed. You can go back and try again.');
      }
    } catch (_) {
      // Transient verify failure — the poll will retry.
    } finally {
      _verifying = false;
    }
  }

  Future<void> _onWebviewReturn() async {
    if (_webviewClosed) return;
    _webviewClosed = true;
    setState(() => _verifying = true);
    // Verify now; if still pending (webhook lag), poll a few times.
    await _verifyOnce();
    if (mounted && _error == null) _startPolling();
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
    if (_isPaystack && widget.paymentUrl != null && !_webviewClosed) {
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
