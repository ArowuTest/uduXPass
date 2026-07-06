import 'package:flutter/material.dart';

/// Branded launch splash, shown for a beat while the app initializes.
/// Ports the uduXPass brand-handoff splash spec 1:1 (see
/// uduXPass — Splash Screen.html): dark background, gradient icon mark,
/// wordmark with the "X" picked out in brand orange, tagline, an animated
/// loading-dot sequence, and a bottom brand strip.
class SplashScreen extends StatefulWidget {
  const SplashScreen({super.key});

  @override
  State<SplashScreen> createState() => _SplashScreenState();
}

class _SplashScreenState extends State<SplashScreen>
    with SingleTickerProviderStateMixin {
  static const _bg = Color(0xFF0A0A0F);
  static const _orange = Color(0xFFFF5A1F);
  static const _amber = Color(0xFFF5A623);

  late final AnimationController _dotsController;

  @override
  void initState() {
    super.initState();
    _dotsController = AnimationController(
      vsync: this,
      duration: const Duration(milliseconds: 1100),
    )..repeat();
  }

  @override
  void dispose() {
    _dotsController.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      backgroundColor: _bg,
      body: Center(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Container(
              width: 88,
              height: 88,
              margin: const EdgeInsets.only(bottom: 24),
              decoration: BoxDecoration(
                borderRadius: BorderRadius.circular(24),
                gradient: const LinearGradient(
                  begin: Alignment.topLeft,
                  end: Alignment.bottomRight,
                  colors: [_orange, _amber],
                ),
                boxShadow: [
                  BoxShadow(
                      color: _orange.withValues(alpha: 0.55),
                      blurRadius: 40),
                  BoxShadow(
                      color: _orange.withValues(alpha: 0.20),
                      blurRadius: 80),
                ],
              ),
              child: CustomPaint(
                size: const Size(44, 44),
                painter: _XMarkPainter(),
              ),
            ),
            RichText(
              text: const TextSpan(
                style: TextStyle(
                  fontSize: 38,
                  fontWeight: FontWeight.w900,
                  letterSpacing: -1,
                  height: 1,
                  color: Colors.white,
                ),
                children: [
                  TextSpan(text: 'udu'),
                  TextSpan(text: 'X', style: TextStyle(color: _orange)),
                  TextSpan(text: 'Pass'),
                ],
              ),
            ),
            const SizedBox(height: 12),
            Text(
              'Your ticket to every moment',
              style: TextStyle(
                fontSize: 13,
                fontWeight: FontWeight.w500,
                letterSpacing: 0.5,
                color: Colors.white.withValues(alpha: 0.5),
              ),
            ),
            const SizedBox(height: 48),
            AnimatedBuilder(
              animation: _dotsController,
              builder: (context, _) {
                final active = (_dotsController.value * 4).floor() % 4;
                return Row(
                  mainAxisSize: MainAxisSize.min,
                  children: List.generate(4, (i) {
                    final on = i <= active;
                    final half = i == active;
                    return Container(
                      width: 7,
                      height: 7,
                      margin: EdgeInsets.only(right: i == 3 ? 0 : 7),
                      decoration: BoxDecoration(
                        shape: BoxShape.circle,
                        color: !on
                            ? Colors.white.withValues(alpha: 0.2)
                            : half
                                ? _orange.withValues(alpha: 0.5)
                                : _orange,
                      ),
                    );
                  }),
                );
              },
            ),
          ],
        ),
      ),
      bottomNavigationBar: SafeArea(
        child: Padding(
          padding: const EdgeInsets.only(bottom: 24),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              Container(
                width: 48,
                height: 3,
                decoration: BoxDecoration(
                  borderRadius: BorderRadius.circular(2),
                  gradient: const LinearGradient(
                      colors: [_orange, _amber]),
                ),
              ),
              const SizedBox(height: 10),
              Text(
                "AFRICA'S PREMIER TICKETING PLATFORM",
                style: TextStyle(
                  fontSize: 11,
                  fontWeight: FontWeight.w600,
                  letterSpacing: 1.5,
                  color: Colors.white.withValues(alpha: 0.3),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

class _XMarkPainter extends CustomPainter {
  @override
  void paint(Canvas canvas, Size size) {
    final paint = Paint()
      ..color = Colors.white
      ..strokeWidth = 5.5
      ..strokeCap = StrokeCap.round
      ..style = PaintingStyle.stroke;
    final w = size.width;
    final h = size.height;
    canvas.drawLine(Offset(w * 0.18, h * 0.18), Offset(w * 0.5, h * 0.5), paint);
    canvas.drawLine(Offset(w * 0.5, h * 0.5), Offset(w * 0.82, h * 0.82), paint);
    canvas.drawLine(Offset(w * 0.5, h * 0.5), Offset(w * 0.82, h * 0.18), paint);
    canvas.drawLine(Offset(w * 0.5, h * 0.5), Offset(w * 0.18, h * 0.82), paint);
  }

  @override
  bool shouldRepaint(covariant CustomPainter oldDelegate) => false;
}
