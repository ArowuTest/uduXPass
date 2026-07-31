import assert from 'node:assert/strict';
import { describe, it } from 'node:test';

import { SERIAL_RE } from './offlineValidation';

describe('offline ticket serial recognition', () => {
  for (const serial of [
    'TIX-ABC123-XYZ789',
    'tix-abc123-xyz789',
    'UDUX-ABC123-XYZ789',
    'udux-abc123-xyz789',
  ]) {
    it(`accepts supported serial ${serial}`, () => {
      assert.equal(SERIAL_RE.test(serial), true);
    });
  }

  for (const serial of [
    'TIX-ABC12-XYZ789',
    'TIX-ABC123-XYZ78',
    'PASS-ABC123-XYZ789',
    'TIX_ABC123_XYZ789',
    'TIX-ABC123-XYZ789-extra',
    'javascript:alert(1)',
  ]) {
    it(`rejects malformed serial ${serial}`, () => {
      assert.equal(SERIAL_RE.test(serial), false);
    });
  }
});
