// Helpers for the painted illustrations: shapes are laid down as flat patches of colour with
// slightly irregular, hand-cut edges. Everything is deterministic, so builds are reproducible.

const n1 = (n: number) => Math.round(n * 10) / 10;

function rng(seed: number) {
  let s = (Math.imul(seed | 0, 2654435761) >>> 0) || 1;
  return () => {
    s ^= s << 13; s >>>= 0;
    s ^= s >>> 17;
    s ^= s << 5; s >>>= 0;
    return (s / 4294967296) * 2 - 1;
  };
}

/** A rectangle cut by hand: corners nudged by up to `j`, each edge bent once. */
export function cut(x: number, y: number, w: number, h: number, seed = 1, j = 2.5): string {
  const r = rng(seed * 97 + x * 7 + y * 13 + w);
  const m = j * 0.7;
  const c = (px: number, py: number) => `${n1(px + r() * j)} ${n1(py + r() * j)}`;
  const along = (a: number, len: number) => n1(a + len * (0.5 + r() * 0.28));
  return (
    `M${c(x, y)}L${along(x, w)} ${n1(y + r() * m)} ${c(x + w, y)} ${n1(x + w + r() * m)} ${along(y, h)} ` +
    `${c(x + w, y + h)} ${along(x, w)} ${n1(y + h + r() * m)} ${c(x, y + h)} ${n1(x + r() * m)} ${along(y, h)}Z`
  );
}

/** A few knife strokes dragged along the long side of a patch, to be drawn as a faint stroke. */
export function dabs(x: number, y: number, w: number, h: number, seed = 1, n = 2): string {
  const r = rng(seed * 53 + x * 3 + y * 11 + h);
  let d = "";
  for (let i = 0; i < n; i++) {
    const t = (i + 0.5) / n + r() * 0.12;
    const a = 0.1 + Math.abs(r()) * 0.25;
    const b = 0.9 - Math.abs(r()) * 0.3;
    d += w >= h
      ? `M${n1(x + w * a)} ${n1(y + h * t)}L${n1(x + w * b)} ${n1(y + h * t + r() * 3)}`
      : `M${n1(x + w * t)} ${n1(y + h * a)}L${n1(x + w * t + r() * 3)} ${n1(y + h * b)}`;
  }
  return d;
}

export type Patch = [number, number, number, number, string];
