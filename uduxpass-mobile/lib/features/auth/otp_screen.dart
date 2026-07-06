import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../auth/auth_controller.dart';
import '../../theme/app_theme.dart';
import '../../widgets/brand_button.dart';
import '../../widgets/otp_field.dart';

const _kResendCooldown = 60;

/// 6-digit OTP verification for phone sign-in.
class OtpScreen extends ConsumerStatefulWidget {
  const OtpScreen({super.key, required this.phone, this.redirect});
  final String phone;
  final String? redirect;

  @override
  ConsumerState<OtpScreen> createState() => _OtpScreenState();
}

class _OtpScreenState extends ConsumerState<OtpScreen> {
  bool _busy = false;
  String? _error;
  String _code = '';
  int _cooldown = _kResendCooldown;
  Timer? _cooldownTimer;

  @override
  void initState() {
    super.initState();
    _startCooldown();
  }

  @override
  void dispose() {
    _cooldownTimer?.cancel();
    super.dispose();
  }

  // Matches the web's 60s resend cooldown — the resend endpoint is
  // per-IP/per-identifier rate-limited server-side, so spamming it just
  // surfaces a confusing error instead of a new code.
  void _startCooldown() {
    setState(() => _cooldown = _kResendCooldown);
    _cooldownTimer?.cancel();
    _cooldownTimer = Timer.periodic(const Duration(seconds: 1), (t) {
      if (!mounted) return;
      if (_cooldown <= 1) {
        t.cancel();
        setState(() => _cooldown = 0);
      } else {
        setState(() => _cooldown -= 1);
      }
    });
  }

  Future<void> _verify([String? code]) async {
    final otp = code ?? _code;
    if (otp.length < 6 || _busy) return;
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      await ref.read(authProvider.notifier).phoneVerify(widget.phone, otp);
      if (!mounted) return;
      context.go(safeRedirect(widget.redirect));
    } catch (e) {
      if (mounted) setState(() => _error = e.toString());
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _resend() async {
    if (_cooldown > 0) return;
    setState(() => _error = null);
    try {
      await ref.read(authProvider.notifier).phoneInitiate(widget.phone);
      if (!mounted) return;
      _startCooldown();
      ScaffoldMessenger.of(context).showSnackBar(
          const SnackBar(content: Text('A new code has been sent.')));
    } catch (e) {
      if (mounted) setState(() => _error = e.toString());
    }
  }

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    return Scaffold(
      appBar: AppBar(title: const Text('Verify your number')),
      body: SafeArea(
        child: Padding(
          padding: const EdgeInsets.all(20),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text('Enter the 6-digit code',
                  style: TextStyle(
                      color: c.textPrimary,
                      fontSize: 22,
                      fontWeight: FontWeight.w800)),
              const SizedBox(height: 6),
              Text('We sent it to ${widget.phone}.',
                  style: TextStyle(color: c.textSecondary)),
              const SizedBox(height: 28),
              OtpField(onCompleted: (code) {
                _code = code;
                _verify(code);
              }),
              const SizedBox(height: 18),
              if (_error != null)
                Container(
                  padding: const EdgeInsets.all(12),
                  decoration: BoxDecoration(
                    color: c.error.withValues(alpha: 0.12),
                    borderRadius: BorderRadius.circular(12),
                    border:
                        Border.all(color: c.error.withValues(alpha: 0.4)),
                  ),
                  child: Text(_error!,
                      style: TextStyle(color: c.error, fontSize: 13)),
                ),
              const Spacer(),
              BrandButton(
                label: 'Verify & continue',
                loading: _busy,
                onPressed: _busy ? null : () => _verify(),
              ),
              const SizedBox(height: 8),
              Center(
                child: TextButton(
                  onPressed: _cooldown > 0 ? null : _resend,
                  child: Text(
                    _cooldown > 0 ? 'Resend in ${_cooldown}s' : 'Resend code',
                    style: TextStyle(
                        color: _cooldown > 0 ? c.textTertiary : c.brand),
                  ),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}
