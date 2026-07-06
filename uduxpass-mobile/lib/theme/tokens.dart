import 'package:flutter/material.dart';

/// Raw design tokens mirrored 1:1 from the web app's design system
/// (uduxpass-web/src/app/globals.css). The mobile app uses the web's PRIMARY
/// buyer aesthetic: the dark, orange→gold-on-near-black "dark-luxury" theme.
///
/// Consume these through the ThemeExtensions in app_theme.dart
/// (context.colors / context.radii / context.shadows) rather than referencing
/// this file directly in widgets, so the palette stays swappable.
class T {
  T._();

  // ── Brand (orange) ──────────────────────────────────────────────────────
  static const brand500 = Color(0xFFFF5A1F); // primary CTA / active
  static const brand600 = Color(0xFFEB4A12); // hover
  static const brand700 = Color(0xFFC23C0E); // pressed

  // ── Accent (gold) ───────────────────────────────────────────────────────
  static const accent500 = Color(0xFFF5A623);
  static const accent600 = Color(0xFFDB8E14);

  // ── Surfaces (dark) ─────────────────────────────────────────────────────
  static const bgPrimary = Color(0xFF0A0A0F); // page background
  static const bgSecondary = Color(0xFF141418); // card / surface
  static const bgTertiary = Color(0xFF1E1E26); // elevated surface
  static const bgOverlay = Color(0xFF16161C); // modal / sheet

  // ── Text ────────────────────────────────────────────────────────────────
  static const textPrimary = Color(0xFFFFFFFF);
  static const textSecondary = Color(0xFFA0A0B0);
  static const textTertiary = Color(0xFF6E6E7E);

  // ── Borders ─────────────────────────────────────────────────────────────
  static const borderPrimary = Color(0xFF2A2A35);
  static const borderSecondary = Color(0xFF202028);

  // ── Status ──────────────────────────────────────────────────────────────
  static const success = Color(0xFF00E676);
  static const error = Color(0xFFFF5A5A);
  static const warning = Color(0xFFF5A623);
  static const info = Color(0xFF4EA1FF);

  // ── Radius scale ────────────────────────────────────────────────────────
  static const radiusSm = 6.0;
  static const radiusMd = 10.0;
  static const radiusLg = 14.0;
  static const radiusXl = 20.0;
  static const radius2xl = 28.0;

  // ── Gradients ───────────────────────────────────────────────────────────
  static const gradientBrand = LinearGradient(
    begin: Alignment.topLeft,
    end: Alignment.bottomRight,
    colors: [brand500, accent500], // 135°, #FF5A1F → #F5A623
  );

  // ── Shadows ─────────────────────────────────────────────────────────────
  static const shadowSm = [
    BoxShadow(color: Color(0x99000000), blurRadius: 8, offset: Offset(0, 2)),
  ];
  static const shadowMd = [
    BoxShadow(color: Color(0x8C000000), blurRadius: 24, offset: Offset(0, 8)),
  ];
  static const shadowLg = [
    BoxShadow(color: Color(0x99000000), blurRadius: 40, offset: Offset(0, 16)),
  ];
  // Orange glow, matches --shadow-brand rgba(255,90,31,0.35).
  static const shadowBrand = [
    BoxShadow(color: Color(0x59FF5A1F), blurRadius: 28, offset: Offset(0, 8)),
  ];
}
