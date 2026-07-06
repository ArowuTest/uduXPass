import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import '../theme/app_theme.dart';
import '../theme/tokens.dart';

/// 6-box OTP input mirroring the web OTPInput: numeric-only, auto-advance,
/// paste-a-whole-code support, brand-colored focus ring.
class OtpField extends StatefulWidget {
  const OtpField({super.key, this.length = 6, required this.onCompleted});

  final int length;
  final ValueChanged<String> onCompleted;

  @override
  State<OtpField> createState() => _OtpFieldState();
}

class _OtpFieldState extends State<OtpField> {
  late final List<TextEditingController> _ctrls;
  late final List<FocusNode> _nodes;

  @override
  void initState() {
    super.initState();
    _ctrls = List.generate(widget.length, (_) => TextEditingController());
    _nodes = List.generate(widget.length, (_) => FocusNode());
  }

  @override
  void dispose() {
    for (final c in _ctrls) {
      c.dispose();
    }
    for (final n in _nodes) {
      n.dispose();
    }
    super.dispose();
  }

  String get _code => _ctrls.map((c) => c.text).join();

  void _handleChange(int i, String v) {
    if (v.length > 1) {
      // Paste: distribute digits across the boxes starting at this one.
      final digits = v.replaceAll(RegExp(r'\D'), '');
      for (var d = 0; d < digits.length && i + d < widget.length; d++) {
        _ctrls[i + d].text = digits[d];
      }
      final last = (i + digits.length - 1).clamp(0, widget.length - 1);
      _nodes[last].requestFocus();
    } else if (v.isNotEmpty && i < widget.length - 1) {
      _nodes[i + 1].requestFocus();
    }
    if (_code.length == widget.length) {
      widget.onCompleted(_code);
    }
  }

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    return Row(
      mainAxisAlignment: MainAxisAlignment.center,
      children: List.generate(widget.length, (i) {
        return Container(
          width: 46,
          height: 56,
          margin: const EdgeInsets.symmetric(horizontal: 4),
          child: TextField(
            controller: _ctrls[i],
            focusNode: _nodes[i],
            textAlign: TextAlign.center,
            keyboardType: TextInputType.number,
            inputFormatters: [FilteringTextInputFormatter.digitsOnly],
            style: TextStyle(
              fontSize: 22,
              fontWeight: FontWeight.w700,
              color: c.textPrimary,
            ),
            decoration: InputDecoration(
              counterText: '',
              contentPadding: EdgeInsets.zero,
              filled: true,
              fillColor: c.surface,
              enabledBorder: OutlineInputBorder(
                borderRadius: BorderRadius.circular(T.radiusLg),
                borderSide: BorderSide(color: c.border),
              ),
              focusedBorder: OutlineInputBorder(
                borderRadius: BorderRadius.circular(T.radiusLg),
                borderSide: BorderSide(color: c.brand, width: 2),
              ),
            ),
            onChanged: (v) => _handleChange(i, v),
            onTap: () => _ctrls[i].selection = TextSelection(
              baseOffset: 0,
              extentOffset: _ctrls[i].text.length,
            ),
          ),
        );
      }),
    );
  }
}
