import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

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

  @override
  Widget build(BuildContext context) {
    return MaterialApp.router(
      title: 'uduXPass',
      debugShowCheckedModeBanner: false,
      theme: buildAppTheme(),
      themeMode: ThemeMode.dark,
      routerConfig: _router,
    );
  }
}
