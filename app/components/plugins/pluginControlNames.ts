/**
 * The name each plugin's controls carry in an order list ("When X runs",
 * "Move X up"): its display name, with its scope and id added when another
 * plugin in the list has the same name, so no two controls share a name.
 */
export function pluginControlNames(
  plugins: { id: string; name: string; scope: string }[],
): string[] {
  const counts = new Map<string, number>();
  for (const p of plugins) counts.set(p.name, (counts.get(p.name) ?? 0) + 1);
  return plugins.map((p) =>
    (counts.get(p.name) ?? 0) > 1 ? `${p.name} (${p.scope}/${p.id})` : p.name,
  );
}
