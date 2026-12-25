// Longest tail shown before it's cut from the start.
const MAX_TAIL = 40;
// How much of its start a shortened tail keeps when another ends alike.
const KEPT_START = 16;

/**
 * Short labels for folder paths shown side by side, such as one library's
 * folders: the folders every path shares are dropped, keeping at least each
 * path's last one, and a tail still too long keeps its end, or its start
 * and end when another tail ends the same way. Show the whole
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
    // Tails that end alike keep their starts, where the paths differ, too.
    const alike = ends.filter((end) => end === ends[i]).length > 1;
    tails.set(
      path,
      alike && whole[i].length > MAX_TAIL
        ? `${whole[i].slice(0, KEPT_START)}…${whole[i].slice(-(MAX_TAIL - KEPT_START - 1))}`
        : ends[i],
    );
  });
  return tails;
};
