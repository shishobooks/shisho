import { formatMetadataFieldLabel } from "@/utils/format";

// Enricher fields the server applies as one setting (FieldGroupEnabled in
// pkg/plugins/field_groups.go): the series name and its number reach a Book
// together, so they share one switch. TestFieldGroups_MatchTheFrontend fails
// when this list and fieldGroups differ.
const FIELD_GROUPS: { key: string; label: string; fields: string[] }[] = [
  {
    key: "series",
    label: "Series and Number",
    fields: ["series", "seriesNumber"],
  },
];

/** The field keys that share `field`'s setting, `field` included. */
export const fieldGroupMembers = (field: string): string[] =>
  FIELD_GROUPS.find((g) => g.fields.includes(field))?.fields ?? [field];

/** One switch in an enricher's Metadata Fields settings. */
export interface FieldSettingRow {
  key: string;
  label: string;
  /** The declared field keys the switch writes. */
  fields: string[];
}

/**
 * An enricher's declared fields as the switches an admin sees: a group gets
 * one row, placed where its first declared member is, holding only the
 * members the enricher declares.
 */
export const fieldSettingRows = (declared: string[]): FieldSettingRow[] => {
  const rows: FieldSettingRow[] = [];
  const seen = new Set<string>();
  for (const field of declared) {
    const group = FIELD_GROUPS.find((g) => g.fields.includes(field));
    const key = group?.key ?? field;
    if (seen.has(key)) continue;
    seen.add(key);
    rows.push(
      group
        ? {
            key,
            label: group.label,
            fields: group.fields.filter((f) => declared.includes(f)),
          }
        : { key, label: formatMetadataFieldLabel(field), fields: [field] },
    );
  }
  return rows;
};

/**
 * Whether a row's fields are on, given saved settings where a missing field
 * is on. When saved members disagree, any member turned off turns the group
 * off, as the server applies it.
 */
export const isFieldGroupEnabled = (
  fields: string[],
  settings: Record<string, boolean | undefined>,
): boolean => fields.every((field) => settings[field] !== false);

/** Settings with every field of a row set to `on`. */
export const setFieldGroup = (
  settings: Record<string, boolean>,
  fields: string[],
  on: boolean,
): Record<string, boolean> => ({
  ...settings,
  ...Object.fromEntries(fields.map((field) => [field, on])),
});
