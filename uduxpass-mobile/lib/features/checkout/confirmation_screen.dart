import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import '../../theme/icons.dart';

import '../../auth/auth_controller.dart';
import '../../theme/app_theme.dart';
import '../../theme/tokens.dart';
import '../../widgets/brand_button.dart';
import '../../widgets/spinner.dart';

/// "You're going!" — post-payment success. Loads the order's tickets so the
/// buyer can jump straight to their QR.
class ConfirmationScreen extends ConsumerStatefulWidget {
  const ConfirmationScreen({super.key, required this.orderId});
  final String orderId;

  @override
  ConsumerState<ConfirmationScreen> createState() =>
      _ConfirmationScreenState();
}

class _ConfirmationScreenState extends ConsumerState<ConfirmationScreen> {
  int _ticketCount = 0;
  bool _loading = true;

  @override
  void initState() {
    super.initState();
    Future.microtask(_load);
  }

  Future<void> _load() async {
    try {
      final api = ref.read(apiProvider);
      final tickets = await api.orderTickets(widget.orderId);
      if (mounted) setState(() => _ticketCount = tickets.length);
    } catch (_) {
      // Tickets may still be generating; the count is best-effort.
    } finally {
      if (mounted) setState(() => _loading = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    return Scaffold(
      body: SafeArea(
        child: Padding(
          padding: const EdgeInsets.all(24),
          child: Column(
            mainAxisAlignment: MainAxisAlignment.center,
            children: [
              Container(
                width: 96,
                height: 96,
                decoration: const BoxDecoration(
                  gradient: T.gradientBrand,
                  shape: BoxShape.circle,
                  boxShadow: T.shadowBrand,
                ),
                child: const Icon(AppIcons.check,
                    color: Colors.white, size: 48),
              ),
              const SizedBox(height: 24),
              Text("You're going! 🎉",
                  style: TextStyle(
                      color: c.textPrimary,
                      fontSize: 26,
                      fontWeight: FontWeight.w800)),
              const SizedBox(height: 8),
              _loading
                  ? const Padding(
                      padding: EdgeInsets.only(top: 8),
                      child: Spinner(size: 20),
                    )
                  : Text(
                      _ticketCount > 0
                          ? 'Your $_ticketCount ticket${_ticketCount == 1 ? '' : 's'} '
                              '${_ticketCount == 1 ? 'is' : 'are'} ready. Show the QR at the gate.'
                          : 'Payment confirmed. Your tickets will appear in My Tickets shortly.',
                      textAlign: TextAlign.center,
                      style: TextStyle(color: c.textSecondary, height: 1.5),
                    ),
              const Spacer(),
              BrandButton(
                label: 'View my tickets',
                icon: AppIcons.ticket,
                onPressed: () => context.go('/tickets'),
              ),
              const SizedBox(height: 10),
              BrandButton(
                label: 'Browse more events',
                variant: BrandButtonVariant.outline,
                onPressed: () => context.go('/'),
              ),
            ],
          ),
        ),
      ),
    );
  }
}
