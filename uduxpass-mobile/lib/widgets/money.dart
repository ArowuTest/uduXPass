import 'package:intl/intl.dart';
import '../config.dart';

/// Formats a NGN amount the way the web app does: ₦12,500 (no decimals for
/// whole amounts, 2 decimals only when there's a fractional part).
String formatMoney(num amount) {
  final hasFraction = amount % 1 != 0;
  final fmt = NumberFormat.currency(
    symbol: AppConfig.currencySymbol,
    decimalDigits: hasFraction ? 2 : 0,
  );
  return fmt.format(amount);
}
