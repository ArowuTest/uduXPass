import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../api/models.dart';
import '../../auth/auth_controller.dart';
import '../../theme/app_theme.dart';
import '../../theme/tokens.dart';
import '../../widgets/spinner.dart';

/// Full-screen admission queue for high-demand on-sales. Polls
/// GET /v1/queue/:eventId/status (which auto-joins on first poll, per the
/// backend) and pops with `true` the moment the buyer is admitted, so the
/// caller can open the tier picker right after. Not shown at all for events
/// where the waiting room isn't enabled — event_detail_screen checks status
/// once before ever pushing this screen.
class WaitingRoomScreen extends ConsumerStatefulWidget {
  const WaitingRoomScreen({super.key, required this.eventId, required this.eventName});
  final String eventId;
  final String eventName;

  @override
  ConsumerState<WaitingRoomScreen> createState() => _WaitingRoomScreenState();
}

class _WaitingRoomScreenState extends ConsumerState<WaitingRoomScreen> {
  Timer? _poll;
  QueueStatus? _status;
  String? _error;

  @override
  void initState() {
    super.initState();
    _tick();
    _poll = Timer.periodic(const Duration(seconds: 3), (_) => _tick());
  }

  @override
  void dispose() {
    _poll?.cancel();
    super.dispose();
  }

  Future<void> _tick() async {
    try {
      final api = ref.read(apiProvider);
      final status = await api.queueStatus(widget.eventId);
      if (!mounted) return;
      setState(() {
        _status = status;
        _error = null;
      });
      if (status.admitted) {
        api.setQueueToken(widget.eventId, status.token);
        _poll?.cancel();
        await Future.delayed(const Duration(milliseconds: 600));
        if (mounted) Navigator.of(context).pop(true);
      }
    } catch (e) {
      if (mounted) setState(() => _error = 'Connection issue — retrying…');
    }
  }

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final st = _status;

    return Scaffold(
      appBar: AppBar(title: const Text('Waiting room')),
      body: Center(
        child: Padding(
          padding: const EdgeInsets.all(28),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              if (st == null)
                const Spinner(size: 34)
              else ...[
                Container(
                  width: 120,
                  height: 120,
                  decoration: BoxDecoration(
                    gradient: T.gradientBrand,
                    shape: BoxShape.circle,
                    boxShadow: T.shadowBrand,
                  ),
                  alignment: Alignment.center,
                  child: Text(
                    '#${st.position}',
                    style: const TextStyle(
                      color: Colors.white,
                      fontSize: 34,
                      fontWeight: FontWeight.w800,
                    ),
                  ),
                ),
                const SizedBox(height: 24),
                Text('You’re in line for',
                    style: TextStyle(color: c.textSecondary, fontSize: 13)),
                const SizedBox(height: 4),
                Text(widget.eventName,
                    textAlign: TextAlign.center,
                    style: TextStyle(
                        color: c.textPrimary,
                        fontSize: 18,
                        fontWeight: FontWeight.w700)),
                const SizedBox(height: 20),
                _StatRow(label: 'People ahead of you', value: '${st.ahead}'),
                _StatRow(label: 'Total waiting', value: '${st.total}'),
                _StatRow(
                  label: 'Estimated wait',
                  value: st.etaSeconds <= 0
                      ? 'Any moment now'
                      : '~${(st.etaSeconds / 60).ceil()} min',
                ),
                const SizedBox(height: 20),
                Text(
                  'Stay on this screen — you’ll be let through automatically. '
                  'Do not refresh or close the app.',
                  textAlign: TextAlign.center,
                  style: TextStyle(color: c.textTertiary, fontSize: 12),
                ),
              ],
              if (_error != null) ...[
                const SizedBox(height: 16),
                Text(_error!, style: TextStyle(color: c.warning, fontSize: 12)),
              ],
            ],
          ),
        ),
      ),
    );
  }
}

class _StatRow extends StatelessWidget {
  const _StatRow({required this.label, required this.value});
  final String label;
  final String value;

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 4),
      child: Row(
        mainAxisAlignment: MainAxisAlignment.spaceBetween,
        children: [
          Text(label, style: TextStyle(color: c.textSecondary, fontSize: 13)),
          Text(value,
              style: TextStyle(
                  color: c.textPrimary,
                  fontSize: 13,
                  fontWeight: FontWeight.w700)),
        ],
      ),
    );
  }
}
