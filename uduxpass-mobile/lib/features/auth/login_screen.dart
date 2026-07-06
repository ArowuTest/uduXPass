import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import '../../theme/icons.dart';

import '../../auth/auth_controller.dart';
import '../../auth/google_auth.dart';
import '../../config.dart';
import '../../theme/app_theme.dart';
import '../../widgets/brand_button.dart';
import '../../widgets/status_badge.dart';

/// Login — phone + OTP first (the primary Nigerian onboarding path, matching
/// the web), with email/password and quick registration as fallbacks.
class LoginScreen extends ConsumerStatefulWidget {
  const LoginScreen({super.key, this.redirect});
  final String? redirect;

  @override
  ConsumerState<LoginScreen> createState() => _LoginScreenState();
}

class _LoginScreenState extends ConsumerState<LoginScreen>
    with SingleTickerProviderStateMixin {
  late final TabController _tabs = TabController(length: 2, vsync: this);

  final _phoneCtrl = TextEditingController();
  final _emailCtrl = TextEditingController();
  final _passwordCtrl = TextEditingController();
  final _firstNameCtrl = TextEditingController();
  final _lastNameCtrl = TextEditingController();

  bool _busy = false;
  bool _registerMode = false;
  bool _obscure = true;
  String? _error;

  @override
  void initState() {
    super.initState();
    // The TabBarView container height depends on the active tab.
    _tabs.addListener(() => setState(() {}));
  }

  @override
  void dispose() {
    _tabs.dispose();
    _phoneCtrl.dispose();
    _emailCtrl.dispose();
    _passwordCtrl.dispose();
    _firstNameCtrl.dispose();
    _lastNameCtrl.dispose();
    super.dispose();
  }

  Future<void> _run(Future<void> Function() op) async {
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      await op();
    } catch (e) {
      if (mounted) setState(() => _error = e.toString());
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  void _goNext() {
    final r = widget.redirect;
    if (r != null && r.isNotEmpty) {
      context.go(r);
    } else {
      context.go('/');
    }
  }

  Future<void> _sendOtp() => _run(() async {
        final phone = _phoneCtrl.text.trim();
        if (phone.length < 7) {
          throw Exception('Enter a valid phone number');
        }
        await ref.read(authProvider.notifier).phoneInitiate(phone);
        if (!mounted) return;
        context.push(
          '/otp?phone=${Uri.encodeComponent(phone)}'
          '${widget.redirect != null ? '&redirect=${Uri.encodeComponent(widget.redirect!)}' : ''}',
        );
      });

  Future<void> _googleSignIn() => _run(() async {
        final idToken = await GoogleAuth.signInIdToken();
        if (idToken == null) return; // user cancelled the picker
        await ref.read(authProvider.notifier).loginGoogle(idToken);
        if (mounted) _goNext();
      });

  Future<void> _emailSubmit() => _run(() async {
        final auth = ref.read(authProvider.notifier);
        if (_registerMode) {
          await auth.registerEmail(
            email: _emailCtrl.text.trim(),
            password: _passwordCtrl.text,
            firstName: _firstNameCtrl.text.trim(),
            lastName: _lastNameCtrl.text.trim(),
          );
        } else {
          await auth.loginEmail(_emailCtrl.text.trim(), _passwordCtrl.text);
        }
        if (mounted) _goNext();
      });

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    return Scaffold(
      appBar: AppBar(title: const BrandWordmark()),
      body: SafeArea(
        child: ListView(
          padding: const EdgeInsets.all(20),
          children: [
            Text('Welcome',
                style: TextStyle(
                    color: c.textPrimary,
                    fontSize: 26,
                    fontWeight: FontWeight.w800)),
            const SizedBox(height: 4),
            Text('Sign in to get your tickets in seconds.',
                style: TextStyle(color: c.textSecondary)),
            const SizedBox(height: 20),
            if (AppConfig.googleSignInEnabled) ...[
              BrandButton(
                label: 'Continue with Google',
                variant: BrandButtonVariant.outline,
                icon: AppIcons.g,
                loading: _busy,
                onPressed: _busy ? null : _googleSignIn,
              ),
              const SizedBox(height: 16),
              Row(
                children: [
                  Expanded(child: Divider(color: c.border)),
                  Padding(
                    padding: const EdgeInsets.symmetric(horizontal: 10),
                    child: Text('or',
                        style: TextStyle(color: c.textTertiary, fontSize: 12)),
                  ),
                  Expanded(child: Divider(color: c.border)),
                ],
              ),
              const SizedBox(height: 16),
            ],
            TabBar(
              controller: _tabs,
              labelColor: c.brand,
              unselectedLabelColor: c.textSecondary,
              indicatorColor: c.brand,
              tabs: const [Tab(text: 'Phone'), Tab(text: 'Email')],
            ),
            const SizedBox(height: 20),
            if (_error != null)
              Container(
                margin: const EdgeInsets.only(bottom: 14),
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
            SizedBox(
              height: _tabs.index == 0 ? 190 : (_registerMode ? 380 : 260),
              child: TabBarView(
                controller: _tabs,
                children: [
                  // ── Phone + OTP ──────────────────────────────────────
                  Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      TextField(
                        controller: _phoneCtrl,
                        keyboardType: TextInputType.phone,
                        decoration: const InputDecoration(
                          hintText: 'e.g. 0803 123 4567',
                          prefixIcon: Icon(AppIcons.phone, size: 18),
                        ),
                      ),
                      const SizedBox(height: 8),
                      Text('We’ll text you a 6-digit code to sign in.',
                          style: TextStyle(
                              color: c.textTertiary, fontSize: 12.5)),
                      const SizedBox(height: 16),
                      BrandButton(
                        label: 'Send code',
                        loading: _busy,
                        onPressed: _busy ? null : _sendOtp,
                      ),
                    ],
                  ),
                  // ── Email / password ────────────────────────────────
                  SingleChildScrollView(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        if (_registerMode) ...[
                          Row(
                            children: [
                              Expanded(
                                child: TextField(
                                  controller: _firstNameCtrl,
                                  decoration: const InputDecoration(
                                      hintText: 'First name'),
                                ),
                              ),
                              const SizedBox(width: 10),
                              Expanded(
                                child: TextField(
                                  controller: _lastNameCtrl,
                                  decoration: const InputDecoration(
                                      hintText: 'Last name'),
                                ),
                              ),
                            ],
                          ),
                          const SizedBox(height: 12),
                        ],
                        TextField(
                          controller: _emailCtrl,
                          keyboardType: TextInputType.emailAddress,
                          decoration: const InputDecoration(
                            hintText: 'Email address',
                            prefixIcon: Icon(AppIcons.mail, size: 18),
                          ),
                        ),
                        const SizedBox(height: 12),
                        TextField(
                          controller: _passwordCtrl,
                          obscureText: _obscure,
                          decoration: InputDecoration(
                            hintText: 'Password',
                            prefixIcon:
                                const Icon(AppIcons.lock, size: 18),
                            suffixIcon: IconButton(
                              icon: Icon(
                                  _obscure
                                      ? AppIcons.eye
                                      : AppIcons.eyeOff,
                                  size: 18),
                              onPressed: () =>
                                  setState(() => _obscure = !_obscure),
                            ),
                          ),
                        ),
                        const SizedBox(height: 16),
                        BrandButton(
                          label:
                              _registerMode ? 'Create account' : 'Sign in',
                          loading: _busy,
                          onPressed: _busy ? null : _emailSubmit,
                        ),
                        const SizedBox(height: 10),
                        Center(
                          child: TextButton(
                            onPressed: () => setState(
                                () => _registerMode = !_registerMode),
                            child: Text(
                              _registerMode
                                  ? 'Have an account? Sign in'
                                  : 'New here? Create an account',
                              style: TextStyle(color: c.brand),
                            ),
                          ),
                        ),
                      ],
                    ),
                  ),
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }
}
