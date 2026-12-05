// The drawing of a Lucide icon, from the lucide-react the web app is built
// with, for the apps' icon scripts.
//
// It reads lucide-react's built modules (dist/esm/icons/<name>.mjs and their
// __iconData export), so a lucide-react upgrade that changes that layout
// fails here rather than drawing nothing.

import { readFile } from "node:fs/promises";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const lucideReact = join(
  dirname(fileURLToPath(import.meta.url)),
  "..",
  "..",
  "node_modules",
  "lucide-react",
);
const iconsDir = join(lucideReact, "dist", "esm", "icons");

// Lucide's license, with Feather's for the icons drawn from it, which an
// app that draws them passes on.
export const license = () => readFile(join(lucideReact, "LICENSE"), "utf8");

// An icon's drawing. A renamed icon's module only re-exports the new name's,
// so it's followed there.
export const iconData = async (name) => {
  const file = join(iconsDir, `${name}.mjs`);
  const alias = /export \{ default \} from '\.\/(.+)\.mjs'/.exec(
    await readFile(file, "utf8"),
  );
  if (alias) return iconData(alias[1]);
  const data = (await import(file)).__iconData;
  if (!data?.node)
    throw new Error(`lucide-react's ${name}.mjs has no __iconData`);
  return data;
};
