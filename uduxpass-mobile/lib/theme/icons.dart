import 'package:flutter/material.dart';

/// Central icon set. Maps the app's semantic icon names to Material's built-in
/// outline glyphs (clean line icons in the same visual family as the web's
/// Lucide set). Using Material icons keeps the icon font built into Flutter —
/// no extra font asset, and no dependency that can break across Flutter SDK
/// upgrades.
class AppIcons {
  AppIcons._();

  static const alertCircle = Icons.error_outline;
  static const armchair = Icons.event_seat_outlined;
  static const calendarDays = Icons.calendar_month_outlined;
  static const calendarX = Icons.event_busy_outlined;
  static const check = Icons.check_rounded;
  static const clock = Icons.schedule_outlined;
  static const compass = Icons.explore_outlined;
  static const creditCard = Icons.credit_card;
  static const eye = Icons.visibility_outlined;
  static const eyeOff = Icons.visibility_off_outlined;
  static const filter = Icons.tune_outlined;
  /// Google icon. Material has no official "G" glyph; the g_translate icon
  /// carries a recognizable "G" without misusing another brand's logo asset.
  static const g = Icons.g_mobiledata_outlined;
  static const imageOff = Icons.broken_image_outlined;
  static const lock = Icons.lock_outline;
  static const logOut = Icons.logout;
  static const mail = Icons.mail_outline;
  static const mapPin = Icons.place_outlined;
  static const phone = Icons.phone_outlined;
  static const qrCode = Icons.qr_code_2;
  static const radio = Icons.live_tv_outlined; // livestream indicator
  static const search = Icons.search;
  static const shieldCheck = Icons.verified_user_outlined;
  static const smartphone = Icons.smartphone_outlined;
  static const tag = Icons.local_offer_outlined;
  static const ticket = Icons.confirmation_number_outlined;
  static const user = Icons.person_outline;
  static const userCircle = Icons.account_circle_outlined;
}
