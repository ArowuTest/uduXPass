import 'package:flutter/material.dart';
import '../theme/app_theme.dart';
import '../theme/tokens.dart';

enum BrandButtonVariant { primary, accent, outline, ghost }

/// The app's primary CTA, mirroring the web Button: a gradient-filled pill for
/// `primary`, gold for `accent`, and bordered/text-only for outline/ghost.
class BrandButton extends StatelessWidget {
  const BrandButton({
    super.key,
    required this.label,
    this.onPressed,
    this.variant = BrandButtonVariant.primary,
    this.icon,
    this.loading = false,
    this.expand = true,
  });

  final String label;
  final VoidCallback? onPressed;
  final BrandButtonVariant variant;
  final IconData? icon;
  final bool loading;
  final bool expand;

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final disabled = onPressed == null || loading;

    final gradient = switch (variant) {
      BrandButtonVariant.primary => T.gradientBrand,
      BrandButtonVariant.accent =>
        const LinearGradient(colors: [T.accent500, T.accent600]),
      _ => null,
    };
    final bg = switch (variant) {
      BrandButtonVariant.outline || BrandButtonVariant.ghost =>
        Colors.transparent,
      _ => null,
    };
    final fg = switch (variant) {
      BrandButtonVariant.primary || BrandButtonVariant.accent => Colors.white,
      _ => c.textPrimary,
    };
    final border = variant == BrandButtonVariant.outline
        ? Border.all(color: c.border)
        : null;

    final child = loading
        ? const SizedBox(
            width: 20,
            height: 20,
            child: CircularProgressIndicator(strokeWidth: 2, color: Colors.white),
          )
        : Row(
            mainAxisSize: expand ? MainAxisSize.max : MainAxisSize.min,
            mainAxisAlignment: MainAxisAlignment.center,
            children: [
              if (icon != null) ...[Icon(icon, size: 18, color: fg), const SizedBox(width: 8)],
              Flexible(
                child: Text(
                  label,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                    color: fg,
                    fontWeight: FontWeight.w700,
                    fontSize: 15,
                  ),
                ),
              ),
            ],
          );

    return Opacity(
      opacity: disabled ? 0.55 : 1,
      child: Material(
        color: Colors.transparent,
        child: InkWell(
          borderRadius: BorderRadius.circular(T.radiusXl),
          onTap: disabled ? null : onPressed,
          child: Ink(
            decoration: BoxDecoration(
              gradient: gradient,
              color: bg,
              border: border,
              borderRadius: BorderRadius.circular(T.radiusXl),
              boxShadow: variant == BrandButtonVariant.primary && !disabled
                  ? T.shadowBrand
                  : null,
            ),
            child: Container(
              height: 52,
              alignment: Alignment.center,
              padding: const EdgeInsets.symmetric(horizontal: 20),
              child: child,
            ),
          ),
        ),
      ),
    );
  }
}
