import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import 'features/splash/splash_screen.dart';
import 'router.dart';
import 'theme/app_theme.dart';

void main() {
  runApp(const ProviderScope(child: UduxPassApp()));
}

class UduxPassApp extends StatefulWidget {
  const UduxPassApp({super.key});

  @override
  State<UduxPassApp> createState() => _UduxPassAppState();
}

class _UduxPassAppState extends State<UduxPassApp> {
  late final _router = buildRouter();
  bool _showSplash = true;

  @override
  void initState() {
    super.initState();
    // Branded launch splash (see uduXPass — Splash Screen.html handoff) shows
    // briefly on cold start, independent of the router/auth-check timing
    // below it — this is purely a launch beat, not a gate.
    Timer(const Duration(milliseconds: 1400), () {
      if (mounted) setState(() => _showSplash = false);
    });
  }

  @override
  Widget build(BuildContext context) {
    if (_showSplash) {
      return MaterialApp(
        title: 'uduXPass',
        debugShowCheckedModeBanner: false,
        theme: buildAppTheme(),
        themeMode: ThemeMode.dark,
        home: const SplashScreen(),
      );
    }
    return MaterialApp.router(
      title: 'uduXPass',
      debugShowCheckedModeBanner: false,
      theme: buildAppTheme(),
      themeMode: ThemeMode.dark,
      routerConfig: _router,
    );
  }
}
