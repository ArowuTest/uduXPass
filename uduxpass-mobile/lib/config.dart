/// App-wide configuration, supplied at build/run time via --dart-define.
///
/// Example:
///   flutter run -d chrome --dart-define=API_BASE_URL=https://uduxpass-api.onrender.com
class AppConfig {
  /// Base URL of the uduXPass backend (no trailing slash). All REST paths are
  /// under `/v1/...`. Defaults to the live Render deployment so the app is
  /// runnable out of the box; override per environment with --dart-define.
  static const String apiBaseUrl = String.fromEnvironment(
    'API_BASE_URL',
    defaultValue: 'https://uduxpass-api.onrender.com',
  );

  /// Currency used across the app (Nigeria-first).
  static const String currencyCode = 'NGN';
  static const String currencySymbol = '₦'; // ₦

  /// Google OAuth client ID for "Continue with Google". This is deliberately
  /// the SAME Web application client ID the Next.js app uses
  /// (NEXT_PUBLIC_GOOGLE_CLIENT_ID) — do not create a separate one. The
  /// backend verifies every Google ID token's `aud` claim against this one
  /// client ID regardless of which app produced it; lib/auth/google_auth.dart
  /// passes it as `serverClientId` on Android/iOS specifically so the token
  /// audience matches this value even though the native sign-in itself is
  /// launched via a separate Android/iOS OAuth client registration (Google
  /// Cloud Console step, not a second value to configure here).
  ///
  /// Optional: the button is only shown when this is set (mirrors
  /// uduxpass-web/src/app/auth/login/page.tsx's same behavior).
  static const String googleClientId =
      String.fromEnvironment('GOOGLE_CLIENT_ID', defaultValue: '');
  static bool get googleSignInEnabled => googleClientId.isNotEmpty;
}
