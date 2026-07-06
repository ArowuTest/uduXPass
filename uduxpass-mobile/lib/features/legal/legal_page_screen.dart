import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';
import 'package:url_launcher/url_launcher.dart';

import '../../theme/app_theme.dart';
import 'legal_content.dart';

/// Renders one of the static/legal pages (About, Contact, Help, Terms,
/// Privacy, Refunds, Cookies) from the content in legal_content.dart —
/// transcribed from uduxpass-web rather than authored fresh, so the policy
/// text stays a single source of truth between web and mobile.
class LegalPageScreen extends StatefulWidget {
  const LegalPageScreen({super.key, required this.page});
  final LegalPage page;

  @override
  State<LegalPageScreen> createState() => _LegalPageScreenState();
}

class _LegalPageScreenState extends State<LegalPageScreen> {
  final _recognizers = <TapGestureRecognizer>[];

  @override
  void dispose() {
    for (final r in _recognizers) {
      r.dispose();
    }
    super.dispose();
  }

  Future<void> _open(String url) async {
    final uri = Uri.parse(url);
    await launchUrl(uri, mode: LaunchMode.externalApplication);
  }

  List<InlineSpan> _spans(Para parts, TextStyle body, TextStyle link) {
    return [
      for (final part in parts)
        if (part is Link)
          TextSpan(
            text: part.label,
            style: link,
            recognizer: _recognizers.addAndReturn(
                TapGestureRecognizer()..onTap = () => _open(part.url)),
          )
        else
          TextSpan(text: part as String, style: body),
    ];
  }

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final body = TextStyle(color: c.textSecondary, fontSize: 14, height: 1.55);
    final link = TextStyle(
        color: c.brand, fontSize: 14, height: 1.55, fontWeight: FontWeight.w600);

    return Scaffold(
      appBar: AppBar(title: Text(widget.page.title)),
      body: ListView(
        padding: const EdgeInsets.all(20),
        children: [
          Text(widget.page.intro,
              style: TextStyle(
                  color: c.textPrimary, fontSize: 15, fontWeight: FontWeight.w600, height: 1.5)),
          if (widget.page.updated != null) ...[
            const SizedBox(height: 6),
            Text('Last updated: ${widget.page.updated}',
                style: TextStyle(color: c.textTertiary, fontSize: 12)),
          ],
          const SizedBox(height: 20),
          for (final block in widget.page.blocks)
            Padding(
              padding: const EdgeInsets.only(bottom: 14),
              child: switch (block) {
                Heading h => Padding(
                    padding: const EdgeInsets.only(top: 6, bottom: 4),
                    child: Text(h.text,
                        style: TextStyle(
                            color: c.textPrimary,
                            fontSize: 16,
                            fontWeight: FontWeight.w800)),
                  ),
                Paragraph p => Text.rich(TextSpan(children: _spans(p.parts, body, link))),
                BulletList l => Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      for (final item in l.items)
                        Padding(
                          padding: const EdgeInsets.only(bottom: 6),
                          child: Row(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Text('•  ', style: body),
                              Expanded(
                                child: Text.rich(
                                    TextSpan(children: _spans(item, body, link))),
                              ),
                            ],
                          ),
                        ),
                    ],
                  ),
              },
            ),
        ],
      ),
    );
  }
}

extension _AddReturn<T> on List<T> {
  T addAndReturn(T value) {
    add(value);
    return value;
  }
}
