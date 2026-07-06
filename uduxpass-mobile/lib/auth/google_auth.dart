import 'package:flutter/foundation.dart' show kIsWeb;
import 'package:google_sign_in/google_sign_in.dart';

import '../config.dart';

/// Thin wrapper around google_sign_in v7's instance/authenticate API,
/// producing the Google ID token the backend's POST /v1/auth/google expects
/// (mirrors the web app's Google Identity Services credential).
///
/// AppConfig.googleClientId is the SAME "Web application" OAuth client ID the
/// Next.js app uses (NEXT_PUBLIC_GOOGLE_CLIENT_ID) — reused deliberately, not
/// duplicated, because the backend verifies every ID token's `aud` claim
/// against that one client ID. It's passed as:
///   - `serverClientId` on native platforms (Android/iOS): this is exactly
///     what serverClientId is for — it makes the native SDK mint a token
///     whose audience is a *different* (server-side/web) client than whatever
///     platform client is doing the native sign-in, so one backend can verify
///     tokens from every platform against a single ID.
///   - `clientId` on web: Flutter web's Google Sign-In requires the web
///     client ID directly.
/// Android/iOS still need their OWN platform-specific OAuth client
/// registered in the same Google Cloud project (Android: package name + SHA-1
/// signing fingerprint; iOS: bundle ID) so the native picker can launch at
/// all — that's a one-time Google Cloud Console step, not a second ID to
/// manage in this code, and google_sign_in auto-detects it from platform
/// config (google-services.json / Info.plist), not from a Dart parameter.
class GoogleAuth {
  static bool _initialized = false;

  static Future<void> _ensureInitialized() async {
    if (_initialized) return;
    await GoogleSignIn.instance.initialize(
      clientId: kIsWeb ? AppConfig.googleClientId : null,
      serverClientId: kIsWeb ? null : AppConfig.googleClientId,
    );
    _initialized = true;
  }

  /// Runs the native Google account picker and returns an ID token, or null
  /// if the user cancels.
  static Future<String?> signInIdToken() async {
    await _ensureInitialized();
    try {
      final account = await GoogleSignIn.instance.authenticate();
      return account.authentication.idToken;
    } on GoogleSignInException catch (e) {
      if (e.code == GoogleSignInExceptionCode.canceled) return null;
      rethrow;
    }
  }
}
