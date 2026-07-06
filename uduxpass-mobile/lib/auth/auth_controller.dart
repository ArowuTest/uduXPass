import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../api/api_client.dart';
import '../api/models.dart';

/// Global API client. One instance for the app's lifetime.
final apiProvider = Provider<ApiClient>((ref) => ApiClient());

/// Validates a post-login `redirect` query param before navigating to it.
/// Mirrors the web's queue-page guard (`redirect.startsWith("/") &&
/// !redirect.startsWith("//")`) — only same-app relative paths are followed;
/// anything else (an absolute URL, or a "//host" protocol-relative one that
/// browsers/some routers would treat as external) falls back to home.
String safeRedirect(String? r) {
  if (r != null && r.isNotEmpty && r.startsWith('/') && !r.startsWith('//')) {
    return r;
  }
  return '/';
}

/// Authentication state: [initializing] is true only during the silent
/// session-restore at app start; [user] is non-null when signed in.
class AuthState {
  const AuthState({this.user, this.initializing = false});
  final UserProfile? user;
  final bool initializing;
  bool get isAuthenticated => user != null;

  AuthState copyWith({UserProfile? user, bool? initializing, bool clearUser = false}) =>
      AuthState(
        user: clearUser ? null : (user ?? this.user),
        initializing: initializing ?? this.initializing,
      );
}

class AuthController extends Notifier<AuthState> {
  ApiClient get _api => ref.read(apiProvider);

  @override
  AuthState build() {
    // Wire session-expiry from the HTTP layer back into UI state.
    _api.onSessionExpired = () => state = const AuthState();
    // Silent restore: refresh-token → access token → profile. Runs once at
    // startup; the router shows the app immediately (browse is public).
    Future.microtask(_restore);
    return const AuthState(initializing: true);
  }

  Future<void> _restore() async {
    try {
      final ok = await _api.refreshSession();
      if (ok) {
        final user = await _api.profile();
        state = AuthState(user: user);
        return;
      }
    } catch (_) {
      // Fall through to signed-out.
    }
    state = const AuthState();
  }

  Future<void> loginEmail(String email, String password) async {
    final s = await _api.loginEmail(email, password);
    state = AuthState(user: s.user);
  }

  Future<void> registerEmail({
    required String email,
    required String password,
    required String firstName,
    required String lastName,
  }) async {
    final s = await _api.registerEmail(
        email: email, password: password, firstName: firstName, lastName: lastName);
    state = AuthState(user: s.user);
  }

  Future<void> loginGoogle(String idToken) async {
    final s = await _api.loginGoogle(idToken);
    state = AuthState(user: s.user);
  }

  Future<void> phoneInitiate(String phone) => _api.phoneInitiate(phone);

  Future<void> phoneVerify(String phone, String otp) async {
    final s = await _api.phoneVerify(phone, otp);
    state = AuthState(user: s.user);
  }

  Future<void> logout() async {
    await _api.logout();
    state = const AuthState();
  }

  Future<void> reloadProfile() async {
    if (!state.isAuthenticated) return;
    state = AuthState(user: await _api.profile());
  }
}

final authProvider =
    NotifierProvider<AuthController, AuthState>(AuthController.new);
