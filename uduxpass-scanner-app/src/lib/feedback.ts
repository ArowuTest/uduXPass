/**
 * Scan feedback — distinct audible + haptic cues so gate staff don't have to read the
 * screen for every scan (essential in loud, fast-moving entry lines).
 *
 * Uses the Web Audio API (synthesised tones, no audio assets) and the Vibration API.
 * Both are best-effort and silently no-op where unsupported (e.g. iOS has no Vibration API).
 */

let audioCtx: AudioContext | null = null;

function ctx(): AudioContext | null {
  try {
    if (!audioCtx) {
      const AC = window.AudioContext || (window as unknown as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext;
      if (!AC) return null;
      audioCtx = new AC();
    }
    if (audioCtx.state === 'suspended') void audioCtx.resume();
    return audioCtx;
  } catch {
    return null;
  }
}

/** Prime the audio context from a user gesture (autoplay policies require this). */
export function primeAudio(): void {
  ctx();
}

function beep(freq: number, durationMs: number, type: OscillatorType, delayMs = 0): void {
  const ac = ctx();
  if (!ac) return;
  try {
    const t0 = ac.currentTime + delayMs / 1000;
    const osc = ac.createOscillator();
    const gain = ac.createGain();
    osc.type = type;
    osc.frequency.value = freq;
    gain.gain.setValueAtTime(0.0001, t0);
    gain.gain.exponentialRampToValueAtTime(0.35, t0 + 0.012);
    gain.gain.exponentialRampToValueAtTime(0.0001, t0 + durationMs / 1000);
    osc.connect(gain);
    gain.connect(ac.destination);
    osc.start(t0);
    osc.stop(t0 + durationMs / 1000 + 0.02);
  } catch {
    /* ignore */
  }
}

function vibrate(pattern: number | number[]): void {
  try {
    if ('vibrate' in navigator) navigator.vibrate(pattern);
  } catch {
    /* ignore */
  }
}

/** Valid ticket — a single bright high beep + short buzz. */
export function feedbackValid(): void {
  beep(1046, 130, 'sine'); // C6
  vibrate(70);
}

/** Already-used / duplicate — two mid beeps + double buzz (distinct from valid & invalid). */
export function feedbackDuplicate(): void {
  beep(660, 90, 'triangle', 0);
  beep(660, 90, 'triangle', 150);
  vibrate([50, 70, 50]);
}

/** Invalid / error — a low square-wave buzzer + long buzz. */
export function feedbackInvalid(): void {
  beep(220, 280, 'square'); // A3
  vibrate([140, 80, 140]);
}

/** Offline scan awaiting reconciliation. Distinct from admission and denial. */
export function feedbackProvisional(): void {
  beep(440, 160, 'sine');
  beep(330, 160, 'sine', 220);
  vibrate([90, 130, 90]);
}
