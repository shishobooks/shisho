// Longest tail shown before it's cut from the start.
const MAX_TAIL = 40;

/**
 * Short labels for folder paths shown side by side, such as one library's
 * folders: the folders every path shares are dropped, keeping at least each
 * path's last one, and a tail still too long keeps its end. Show the whole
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
  const tails = new Map<string, string>();
  paths.forEach((path, i) => {
    let tail = shared > 0 ? `…/${parts[i].slice(shared).join("/")}` : path;
    if (tail.length > MAX_TAIL) tail = `…${tail.slice(-(MAX_TAIL - 1))}`;
    tails.set(path, tail);
  });
  return tails;
};
