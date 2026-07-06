import 'package:flutter/material.dart';
import 'package:google_fonts/google_fonts.dart';
import 'tokens.dart';

/// ThemeExtension carrying the full token palette so widgets read semantic
/// names (context.colors.brand) instead of raw hex. Mirrors the web's CSS
/// custom properties.
@immutable
class AppColors extends ThemeExtension<AppColors> {
  const AppColors({
    required this.brand,
    required this.brandHover,
    required this.accent,
    required this.bg,
    required this.surface,
    required this.surfaceElevated,
    required this.overlay,
    required this.textPrimary,
    required this.textSecondary,
    required this.textTertiary,
    required this.border,
    required this.borderSubtle,
    required this.success,
    required this.error,
    required this.warning,
    required this.info,
  });

  final Color brand;
  final Color brandHover;
  final Color accent;
  final Color bg;
  final Color surface;
  final Color surfaceElevated;
  final Color overlay;
  final Color textPrimary;
  final Color textSecondary;
  final Color textTertiary;
  final Color border;
  final Color borderSubtle;
  final Color success;
  final Color error;
  final Color warning;
  final Color info;

  static const dark = AppColors(
    brand: T.brand500,
    brandHover: T.brand600,
    accent: T.accent500,
    bg: T.bgPrimary,
    surface: T.bgSecondary,
    surfaceElevated: T.bgTertiary,
    overlay: T.bgOverlay,
    textPrimary: T.textPrimary,
    textSecondary: T.textSecondary,
    textTertiary: T.textTertiary,
    border: T.borderPrimary,
    borderSubtle: T.borderSecondary,
    success: T.success,
    error: T.error,
    warning: T.warning,
    info: T.info,
  );

  @override
  AppColors copyWith({
    Color? brand,
    Color? brandHover,
    Color? accent,
    Color? bg,
    Color? surface,
    Color? surfaceElevated,
    Color? overlay,
    Color? textPrimary,
    Color? textSecondary,
    Color? textTertiary,
    Color? border,
    Color? borderSubtle,
    Color? success,
    Color? error,
    Color? warning,
    Color? info,
  }) {
    return AppColors(
      brand: brand ?? this.brand,
      brandHover: brandHover ?? this.brandHover,
      accent: accent ?? this.accent,
      bg: bg ?? this.bg,
      surface: surface ?? this.surface,
      surfaceElevated: surfaceElevated ?? this.surfaceElevated,
      overlay: overlay ?? this.overlay,
      textPrimary: textPrimary ?? this.textPrimary,
      textSecondary: textSecondary ?? this.textSecondary,
      textTertiary: textTertiary ?? this.textTertiary,
      border: border ?? this.border,
      borderSubtle: borderSubtle ?? this.borderSubtle,
      success: success ?? this.success,
      error: error ?? this.error,
      warning: warning ?? this.warning,
      info: info ?? this.info,
    );
  }

  @override
  AppColors lerp(ThemeExtension<AppColors>? other, double t) {
    if (other is! AppColors) return this;
    return AppColors(
      brand: Color.lerp(brand, other.brand, t)!,
      brandHover: Color.lerp(brandHover, other.brandHover, t)!,
      accent: Color.lerp(accent, other.accent, t)!,
      bg: Color.lerp(bg, other.bg, t)!,
      surface: Color.lerp(surface, other.surface, t)!,
      surfaceElevated: Color.lerp(surfaceElevated, other.surfaceElevated, t)!,
      overlay: Color.lerp(overlay, other.overlay, t)!,
      textPrimary: Color.lerp(textPrimary, other.textPrimary, t)!,
      textSecondary: Color.lerp(textSecondary, other.textSecondary, t)!,
      textTertiary: Color.lerp(textTertiary, other.textTertiary, t)!,
      border: Color.lerp(border, other.border, t)!,
      borderSubtle: Color.lerp(borderSubtle, other.borderSubtle, t)!,
      success: Color.lerp(success, other.success, t)!,
      error: Color.lerp(error, other.error, t)!,
      warning: Color.lerp(warning, other.warning, t)!,
      info: Color.lerp(info, other.info, t)!,
    );
  }
}

/// Convenience accessor: context.colors.brand
extension AppColorsX on BuildContext {
  AppColors get colors =>
      Theme.of(this).extension<AppColors>() ?? AppColors.dark;
}

/// Builds the app's dark ThemeData with Inter type + the AppColors extension.
ThemeData buildAppTheme() {
  const c = AppColors.dark;
  final base = ThemeData(
    useMaterial3: true,
    brightness: Brightness.dark,
    scaffoldBackgroundColor: c.bg,
    colorScheme: const ColorScheme.dark(
      primary: T.brand500,
      secondary: T.accent500,
      surface: T.bgSecondary,
      error: T.error,
      onPrimary: Colors.white,
      onSurface: T.textPrimary,
    ),
  );

  final textTheme = GoogleFonts.interTextTheme(base.textTheme).apply(
    bodyColor: c.textPrimary,
    displayColor: c.textPrimary,
  );

  return base.copyWith(
    textTheme: textTheme,
    extensions: const [c],
    appBarTheme: const AppBarTheme(
      backgroundColor: T.bgPrimary,
      surfaceTintColor: Colors.transparent,
      elevation: 0,
      centerTitle: false,
      foregroundColor: T.textPrimary,
    ),
    dividerColor: c.border,
    inputDecorationTheme: InputDecorationTheme(
      filled: true,
      fillColor: c.surface,
      hintStyle: const TextStyle(color: T.textTertiary),
      contentPadding: const EdgeInsets.symmetric(horizontal: 14, vertical: 14),
      border: OutlineInputBorder(
        borderRadius: BorderRadius.circular(T.radiusXl),
        borderSide: const BorderSide(color: T.borderPrimary),
      ),
      enabledBorder: OutlineInputBorder(
        borderRadius: BorderRadius.circular(T.radiusXl),
        borderSide: const BorderSide(color: T.borderPrimary),
      ),
      focusedBorder: OutlineInputBorder(
        borderRadius: BorderRadius.circular(T.radiusXl),
        borderSide: const BorderSide(color: T.brand500, width: 2),
      ),
      errorBorder: OutlineInputBorder(
        borderRadius: BorderRadius.circular(T.radiusXl),
        borderSide: const BorderSide(color: T.error),
      ),
    ),
    bottomNavigationBarTheme: const BottomNavigationBarThemeData(
      backgroundColor: T.bgOverlay,
      selectedItemColor: T.brand500,
      unselectedItemColor: T.textTertiary,
      type: BottomNavigationBarType.fixed,
    ),
    snackBarTheme: const SnackBarThemeData(
      backgroundColor: T.bgTertiary,
      contentTextStyle: TextStyle(color: T.textPrimary),
      behavior: SnackBarBehavior.floating,
    ),
  );
}
