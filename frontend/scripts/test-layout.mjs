import assert from 'node:assert/strict';
import {
  computeDownscaleFactor,
  computeFixedGridLayout,
  parseScaleQuery,
} from '../src/layout.ts';

function runTests() {
  // 1. parseScaleQuery
  assert.equal(parseScaleQuery(''), null);
  assert.equal(parseScaleQuery('?foo=bar'), null);
  assert.equal(parseScaleQuery('?scale=0.9'), 0.9);
  assert.equal(parseScaleQuery('?foo=1&scale=1.25'), 1.25);
  assert.equal(parseScaleQuery('?scale=99'), 2.0);
  assert.equal(parseScaleQuery('?scale=0.01'), 0.25);
  assert.equal(parseScaleQuery('?scale=abc'), null);
  assert.equal(parseScaleQuery('?scale=-2'), null);
  assert.equal(parseScaleQuery('?scale=0'), null);
  assert.equal(parseScaleQuery('?scale=Infinity'), null);

  const baseInput = {
    cols: 80,
    rows: 24,
    scaleMode: 'maximize',
    scaleRatio: 0.98,
    queryScale: null,
    baseFontSize: 16,
    minFontSize: 10,
    maxFontSize: 48,
    cellWidthPerPx: 0.5,
    cellHeightPerPx: 1.0,
  };

  // 2. Desktop 1920x960 -> crisp native integer fontSize, zero CSS scaling
  {
    const res = computeFixedGridLayout({
      ...baseInput,
      viewportWidth: 1920,
      viewportHeight: 960,
    });
    assert.equal(res.fontSize, 39);
    assert.equal(res.cssScale, 1);
  }

  // 3. Laptop 1280x620 -> crisp native integer fontSize
  {
    const res = computeFixedGridLayout({
      ...baseInput,
      viewportWidth: 1280,
      viewportHeight: 620,
    });
    assert.equal(res.fontSize, 25);
    assert.equal(res.cssScale, 1);
  }

  // 4. Small desktop 640x480 with scaleRatio=1.0 -> exact 16px native
  {
    const res = computeFixedGridLayout({
      ...baseInput,
      scaleRatio: 1.0,
      viewportWidth: 640,
      viewportHeight: 480,
    });
    assert.equal(res.fontSize, 16);
    assert.equal(res.cssScale, 1);
  }

  // 5. Mobile portrait 390x844 -> clamps at minFontSize=10 + downscale-only CSS fallback
  {
    const res = computeFixedGridLayout({
      ...baseInput,
      viewportWidth: 390,
      viewportHeight: 844,
    });
    assert.equal(res.fontSize, 10);
    assert.ok(res.cssScale < 1 && res.cssScale > 0, `expected downscale < 1, got ${res.cssScale}`);
    assert.ok(80 * 0.5 * res.fontSize * res.cssScale <= 390 + 1e-6);
    assert.ok(24 * 1.0 * res.fontSize * res.cssScale <= 844 + 1e-6);
  }

  // 6. Ultra-narrow 320x480 with minFontSize=12 -> full 80x24 preserved
  {
    const res = computeFixedGridLayout({
      ...baseInput,
      scaleRatio: 1.0,
      minFontSize: 12,
      viewportWidth: 320,
      viewportHeight: 480,
    });
    assert.equal(res.fontSize, 12);
    assert.ok(Math.abs(res.cssScale - 320 / 480) < 1e-6);
    assert.ok(80 * 0.5 * res.fontSize * res.cssScale <= 320 + 1e-6);
  }

  // 7. Short landscape 800x200 -> vertical downscale fallback
  {
    const res = computeFixedGridLayout({
      ...baseInput,
      scaleRatio: 1.0,
      viewportWidth: 800,
      viewportHeight: 200,
    });
    assert.equal(res.fontSize, 10);
    assert.ok(Math.abs(res.cssScale - 200 / 240) < 1e-6);
  }

  // 8. 4K 3840x2160 capped by maxFontSize=48 -> never CSS upscaled
  {
    const res = computeFixedGridLayout({
      ...baseInput,
      viewportWidth: 3840,
      viewportHeight: 2160,
    });
    assert.equal(res.fontSize, 48);
    assert.equal(res.cssScale, 1);
  }

  // 9. Fixed mode on large screen uses baseFontSize * scaleRatio
  {
    const res = computeFixedGridLayout({
      ...baseInput,
      scaleMode: 'fixed',
      baseFontSize: 16,
      scaleRatio: 1.25,
      viewportWidth: 1920,
      viewportHeight: 1080,
    });
    assert.equal(res.fontSize, 20);
    assert.equal(res.cssScale, 1);
  }

  // 10. Fixed mode on small screen still guarantees complete 80x24 via downscale
  {
    const res = computeFixedGridLayout({
      ...baseInput,
      scaleMode: 'fixed',
      baseFontSize: 16,
      scaleRatio: 1.5,
      viewportWidth: 640,
      viewportHeight: 480,
    });
    assert.equal(res.fontSize, 24);
    assert.ok(Math.abs(res.cssScale - 640 / 960) < 1e-6);
    assert.ok(80 * 0.5 * res.fontSize * res.cssScale <= 640 + 1e-6);
    assert.ok(24 * 1.0 * res.fontSize * res.cssScale <= 480 + 1e-6);
  }

  // 11. Query ?scale=0.9 shrinks maximize fill; ?scale=2.0 still never overflows viewport
  {
    const smaller = computeFixedGridLayout({
      ...baseInput,
      queryScale: 0.9,
      viewportWidth: 1920,
      viewportHeight: 960,
    });
    assert.equal(smaller.fontSize, 35);
    assert.equal(smaller.cssScale, 1);

    const extreme = computeFixedGridLayout({
      ...baseInput,
      queryScale: 2.0,
      viewportWidth: 1920,
      viewportHeight: 960,
    });
    assert.equal(extreme.fontSize, 40);
    assert.equal(extreme.cssScale, 1);
  }

  // 12. computeDownscaleFactor never upscales and shrinks when DOM overflows
  assert.equal(computeDownscaleFactor(1280, 720, 1000, 600), 1);
  assert.ok(Math.abs(computeDownscaleFactor(390, 844, 420, 250) - 390 / 420) < 1e-6);
  assert.ok(Math.abs(computeDownscaleFactor(800, 200, 420, 250) - 200 / 250) < 1e-6);

  console.log('All layout unit tests passed (12 assertions groups).');
}

runTests();
