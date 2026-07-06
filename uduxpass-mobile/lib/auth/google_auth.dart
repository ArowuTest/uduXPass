import 'package:google_sign_in/google_sign_in.dart';

import '../config.dart';

/// Thin wrapper around google_sign_in v7's instance/authenticate API,
/// producing the Google ID token the backend's POST /v1/auth/google expects
/// (mirrors the web app's Google Identity Services credential).
class GoogleAuth {
  static bool _initialized = false;

  static Future<void> _ensureInitialized() async {
    if (_initialized) return;
    await GoogleSignIn.instance.initialize(clientId: AppConfig.googleClientId);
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
