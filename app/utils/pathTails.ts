// Longest tail shown before it's cut from the start.
const MAX_TAIL = 40;

/**
 * Short labels for folder paths shown side by side, such as one library's
 * folders: the folders every path shares are dropped, keeping at least each
 * path's last one, and a tail still too long keeps its end, unless another
 * tail would end the same way. Show the whole
 * path somewhere too, as a tooltip.
 */
export const pathTails = (paths: string[]): Map<string, string> => {
  const parts = paths.map((p) => p.split(/[\\/]/).filter(Boolean));
  let shared = 0;
  if (paths.length > 1) {
    const shortest = Math.min(...parts.map((p) => p.length));
    while (
      shared < shortest - 1 &&
      parts.every((p) => p[shared] === parts[0][shared])
    ) {
      shared++;
    }
  }
  const whole = paths.map((path, i) =>
    shared > 0 ? `…/${parts[i].slice(shared).join("/")}` : path,
  );
  const ends = whole.map((tail) =>
    tail.length > MAX_TAIL ? `…${tail.slice(-(MAX_TAIL - 1))}` : tail,
  );
  const tails = new Map<string, string>();
  paths.forEach((path, i) => {
    // Shortened tails that end alike would look the same, so they're shown
    // whole.
    const alike = ends.filter((end) => end === ends[i]).length > 1;
    tails.set(path, alike ? whole[i] : ends[i]);
  });
  return tails;
};
