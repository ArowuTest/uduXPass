import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import '../../theme/icons.dart';

import '../../api/api_client.dart';
import '../../auth/auth_controller.dart';
import '../../theme/app_theme.dart';
import '../../theme/tokens.dart';
import '../../widgets/brand_button.dart';
import '../../widgets/otp_field.dart';

enum _Field { email, phone }

/// Profile tab: account info + logout, with OTP-verified email/phone change
/// mirroring the web dashboard's takeover-protected contact-change flow
/// (request a code to the NEW value, confirm with the code — the change only
/// applies once confirmed, so a hijacked session can't silently rebind the
/// account). Presented as a bottom sheet here (native pattern) instead of the
/// web's inline expanding row, but the request/confirm/resend/cancel steps
/// and error handling match 1:1.
class ProfileScreen extends ConsumerWidget {
  const ProfileScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final c = context.colors;
    final auth = ref.watch(authProvider);

    if (!auth.isAuthenticated) {
      return Scaffold(
        appBar: AppBar(title: const Text('Profile')),
        body: Center(
          child: Padding(
            padding: const EdgeInsets.all(28),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                Icon(AppIcons.userCircle,
                    size: 46, color: c.textTertiary),
                const SizedBox(height: 14),
                Text('You’re not signed in',
                    style: TextStyle(
                        color: c.textPrimary,
                        fontSize: 17,
                        fontWeight: FontWeight.w700)),
                const SizedBox(height: 20),
                BrandButton(
                    label: 'Sign in',
                    expand: false,
                    onPressed: () => context.push('/login')),
              ],
            ),
          ),
        ),
      );
    }

    final user = auth.user!;
    return Scaffold(
      appBar: AppBar(title: const Text('Profile')),
      body: ListView(
        padding: const EdgeInsets.all(20),
        children: [
          Center(
            child: Container(
              width: 84,
              height: 84,
              decoration: const BoxDecoration(
                  gradient: T.gradientBrand, shape: BoxShape.circle),
              child: Center(
                child: Text(
                  _initials(user.displayName),
                  style: const TextStyle(
                      color: Colors.white,
                      fontSize: 30,
                      fontWeight: FontWeight.w800),
                ),
              ),
            ),
          ),
          const SizedBox(height: 14),
          Center(
            child: Text(user.displayName,
                style: TextStyle(
                    color: c.textPrimary,
                    fontSize: 20,
                    fontWeight: FontWeight.w800)),
          ),
          const SizedBox(height: 24),
          _InfoTile(
            icon: AppIcons.mail,
            label: 'Email',
            value: user.email,
            verified: user.email != null && user.emailVerified,
            actionLabel: user.email != null ? 'Change' : 'Add email',
            onEdit: () => _openChangeSheet(context, ref, field: _Field.email),
          ),
          _InfoTile(
            icon: AppIcons.phone,
            label: 'Phone',
            value: user.phone,
            verified: user.phone != null && user.phoneVerified,
            actionLabel: user.phone != null ? 'Change' : 'Add phone',
            onEdit: () => _openChangeSheet(context, ref, field: _Field.phone),
          ),
          const SizedBox(height: 28),
          BrandButton(
            label: 'Log out',
            variant: BrandButtonVariant.outline,
            icon: AppIcons.logOut,
            onPressed: () async {
              await ref.read(authProvider.notifier).logout();
              if (context.mounted) context.go('/');
            },
          ),
        ],
      ),
    );
  }

  String _initials(String name) {
    final parts = name.trim().split(RegExp(r'\s+'));
    if (parts.isEmpty || parts.first.isEmpty) return 'U';
    if (parts.length == 1) return parts.first[0].toUpperCase();
    return (parts.first[0] + parts.last[0]).toUpperCase();
  }

  void _openChangeSheet(BuildContext context, WidgetRef ref,
      {required _Field field}) {
    showModalBottomSheet(
      context: context,
      isScrollControlled: true,
      backgroundColor: Colors.transparent,
      builder: (_) => _ChangeContactSheet(field: field, ref: ref),
    );
  }
}

class _InfoTile extends StatelessWidget {
  const _InfoTile({
    required this.icon,
    required this.label,
    required this.value,
    required this.verified,
    required this.actionLabel,
    required this.onEdit,
  });
  final IconData icon;
  final String label;
  final String? value;
  final bool verified;
  final String actionLabel;
  final VoidCallback onEdit;

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    return Container(
      margin: const EdgeInsets.only(bottom: 10),
      padding: const EdgeInsets.all(14),
      decoration: BoxDecoration(
        color: c.surface,
        borderRadius: BorderRadius.circular(T.radiusLg),
        border: Border.all(color: c.border),
      ),
      child: Row(
        children: [
          Icon(icon, size: 18, color: c.textSecondary),
          const SizedBox(width: 12),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(label,
                    style: TextStyle(color: c.textTertiary, fontSize: 12)),
                const SizedBox(height: 2),
                Row(
                  children: [
                    Flexible(
                      child: Text(value ?? 'Not set',
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(
                              color: value != null
                                  ? c.textPrimary
                                  : c.textTertiary,
                              fontWeight: FontWeight.w600)),
                    ),
                    if (value != null) ...[
                      const SizedBox(width: 6),
                      Text(verified ? 'Verified' : 'Unverified',
                          style: TextStyle(
                              fontSize: 10.5,
                              fontWeight: FontWeight.w700,
                              color: verified ? c.success : c.warning)),
                    ],
                  ],
                ),
              ],
            ),
          ),
          TextButton(
            onPressed: onEdit,
            child: Text(actionLabel,
                style: TextStyle(color: c.brand, fontWeight: FontWeight.w700)),
          ),
        ],
      ),
    );
  }
}

/// Two-step change flow: enter the new value → send code → enter the code →
/// confirm. Mirrors uduxpass-web's dashboard `renderContactRow` state machine.
class _ChangeContactSheet extends StatefulWidget {
  const _ChangeContactSheet({required this.field, required this.ref});
  final _Field field;
  final WidgetRef ref;

  @override
  State<_ChangeContactSheet> createState() => _ChangeContactSheetState();
}

class _ChangeContactSheetState extends State<_ChangeContactSheet> {
  final _valueCtrl = TextEditingController();
  bool _codeStep = false;
  bool _busy = false;
  String? _error;

  bool get _isEmail => widget.field == _Field.email;

  @override
  void dispose() {
    _valueCtrl.dispose();
    super.dispose();
  }

  Future<void> _sendCode() async {
    final val = _valueCtrl.text.trim();
    if (val.isEmpty) {
      setState(() =>
          _error = _isEmail ? 'Enter an email address' : 'Enter a phone number');
      return;
    }
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final api = widget.ref.read(apiProvider);
      if (_isEmail) {
        await api.requestEmailChange(val);
      } else {
        await api.requestPhoneChange(val);
      }
      if (!mounted) return;
      setState(() => _codeStep = true);
    } on ApiException catch (e) {
      if (mounted) setState(() => _error = e.message);
    } catch (e) {
      if (mounted) setState(() => _error = "Couldn't send the code. Try again.");
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _verifyCode(String code) async {
    final val = _valueCtrl.text.trim();
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final api = widget.ref.read(apiProvider);
      if (_isEmail) {
        await api.confirmEmailChange(val, code);
      } else {
        await api.confirmPhoneChange(val, code);
      }
      await widget.ref.read(authProvider.notifier).reloadProfile();
      if (!mounted) return;
      Navigator.of(context).pop();
      ScaffoldMessenger.of(context).showSnackBar(SnackBar(
          content: Text(_isEmail
              ? 'Email updated and verified'
              : 'Phone updated and verified')));
    } on ApiException catch (e) {
      if (mounted) setState(() => _error = e.message);
    } catch (e) {
      if (mounted) setState(() => _error = "That code didn't work. Try again.");
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    return Padding(
      padding: EdgeInsets.only(
        left: 20,
        right: 20,
        top: 20,
        bottom: MediaQuery.of(context).viewInsets.bottom + 24,
      ),
      child: Container(
        decoration: BoxDecoration(
          color: c.surfaceElevated,
          borderRadius:
              BorderRadius.vertical(top: Radius.circular(T.radiusXl)),
        ),
        padding: const EdgeInsets.all(20),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              _isEmail ? 'Change email' : 'Change phone',
              style: TextStyle(
                  color: c.textPrimary,
                  fontSize: 18,
                  fontWeight: FontWeight.w800),
            ),
            const SizedBox(height: 16),
            if (!_codeStep) ...[
              TextField(
                controller: _valueCtrl,
                autofocus: true,
                keyboardType:
                    _isEmail ? TextInputType.emailAddress : TextInputType.phone,
                decoration: InputDecoration(
                  hintText: _isEmail ? 'you@example.com' : '08012345678',
                  prefixIcon: Icon(_isEmail ? AppIcons.mail : AppIcons.phone,
                      size: 18),
                ),
              ),
              if (_error != null) ...[
                const SizedBox(height: 8),
                Text(_error!, style: TextStyle(color: c.error, fontSize: 12.5)),
              ],
              const SizedBox(height: 16),
              Row(
                children: [
                  Expanded(
                    child: BrandButton(
                        label: 'Send code',
                        loading: _busy,
                        onPressed: _busy ? null : _sendCode),
                  ),
                  const SizedBox(width: 10),
                  TextButton(
                    onPressed: _busy ? null : () => Navigator.of(context).pop(),
                    child: const Text('Cancel'),
                  ),
                ],
              ),
            ] else ...[
              Text(
                'Enter the code sent to ${_valueCtrl.text.trim()}.',
                style: TextStyle(color: c.textSecondary, fontSize: 13),
              ),
              const SizedBox(height: 16),
              OtpField(onCompleted: _verifyCode),
              if (_error != null) ...[
                const SizedBox(height: 12),
                Text(_error!,
                    textAlign: TextAlign.center,
                    style: TextStyle(color: c.error, fontSize: 12.5)),
              ],
              if (_busy) ...[
                const SizedBox(height: 14),
                const Center(
                    child: SizedBox(
                        width: 20,
                        height: 20,
                        child: CircularProgressIndicator(strokeWidth: 2))),
              ],
              const SizedBox(height: 16),
              Row(
                mainAxisAlignment: MainAxisAlignment.center,
                children: [
                  TextButton(
                    onPressed: _busy ? null : _sendCode,
                    child: const Text('Resend'),
                  ),
                  TextButton(
                    onPressed: _busy ? null : () => Navigator.of(context).pop(),
                    child: const Text('Cancel'),
                  ),
                ],
              ),
            ],
          ],
        ),
      ),
    );
  }
}
