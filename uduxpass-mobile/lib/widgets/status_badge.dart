import 'package:flutter/material.dart';
import '../theme/app_theme.dart';

enum BadgeVariant { neutral, success, warning, error, info, accent }

/// Pill badge with a semi-transparent fill + matching border, mirroring the
/// web Badge variants.
class StatusBadge extends StatelessWidget {
  const StatusBadge(this.label, {super.key, this.variant = BadgeVariant.neutral});

  final String label;
  final BadgeVariant variant;

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final base = switch (variant) {
      BadgeVariant.success => c.success,
      BadgeVariant.warning => c.warning,
      BadgeVariant.error => c.error,
      BadgeVariant.info => c.info,
      BadgeVariant.accent => c.accent,
      BadgeVariant.neutral => c.textSecondary,
    };
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 4),
      decoration: BoxDecoration(
        color: base.withValues(alpha: 0.14),
        borderRadius: BorderRadius.circular(999),
        border: Border.all(color: base.withValues(alpha: 0.35)),
      ),
      child: Text(
        label,
        style: TextStyle(
          color: base,
          fontSize: 11.5,
          fontWeight: FontWeight.w600,
        ),
      ),
    );
  }
}

/// Small dot used for "live"/availability indicators on cards.
class Dot extends StatelessWidget {
  const Dot(this.color, {super.key, this.size = 8});
  final Color color;
  final double size;
  @override
  Widget build(BuildContext context) => Container(
        width: size,
        height: size,
        decoration: BoxDecoration(color: color, shape: BoxShape.circle),
      );
}

/// The gradient "udu X Pass" wordmark used in the app bar.
class BrandWordmark extends StatelessWidget {
  const BrandWordmark({super.key, this.fontSize = 20});
  final double fontSize;
  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    return RichText(
      text: TextSpan(
        style: TextStyle(fontSize: fontSize, fontWeight: FontWeight.w900, color: c.textPrimary),
        children: [
          const TextSpan(text: 'udu'),
          TextSpan(text: 'X', style: TextStyle(color: c.brand)),
          const TextSpan(text: 'Pass'),
        ],
      ),
    );
  }
}
