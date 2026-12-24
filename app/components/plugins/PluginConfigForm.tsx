import equal from "fast-deep-equal";
import { Loader2 } from "lucide-react";
import { useEffect, useId, useMemo, useRef, useState } from "react";
import { toast } from "sonner";

import LoadingSpinner from "@/components/library/LoadingSpinner";
import ReadOnlyNotice from "@/components/library/ReadOnlyNotice";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import {
  usePluginConfig,
  useSavePluginConfig,
  useSavePluginFieldSettings,
  type ConfigField,
} from "@/hooks/queries/plugins";
import { toastRequestError } from "@/libraries/api";
import { ConfigSecretMask } from "@/types";
import {
  fieldSettingRows,
  isFieldGroupEnabled,
  setFieldGroup,
} from "@/utils/pluginFieldGroups";

// keepEdits returns next with each of keys the admin changed in draft
// (where draft differs from base, the snapshot it started from) kept as
// drafted.
const keepEdits = <T,>(
  next: Record<string, T>,
  draft: Record<string, T>,
  base: Record<string, T>,
  keys: string[],
): Record<string, T> => {
  const merged = { ...next };
  for (const key of keys) {
    if (key in draft && draft[key] !== base[key]) {
      merged[key] = draft[key];
    }
  }
  return merged;
};

export interface PluginConfigFormProps {
  canWrite: boolean;
  id: string;
  onDirtyChange?: (isDirty: boolean) => void;
  scope: string;
}

export const PluginConfigForm = ({
  canWrite,
  id,
  onDirtyChange,
  scope,
}: PluginConfigFormProps) => {
  const { data, isLoading, dataUpdatedAt } = usePluginConfig(scope, id);
  const saveConfig = useSavePluginConfig();
  const saveFieldSettings = useSavePluginFieldSettings();
  const metadataFieldsLabelId = useId();

  const [formValues, setFormValues] = useState<Record<string, string>>({});
  const [fieldSettings, setFieldSettings] = useState<Record<string, boolean>>(
    {},
  );
  const [confidenceThreshold, setConfidenceThreshold] = useState<number | null>(
    null,
  );
  // Saved secrets the admin chose to clear on the next save. Clearing and
  // replacing exclude each other: clearing empties the field, and typing in
  // a cleared field replaces the saved value instead.
  const [clearedSecrets, setClearedSecrets] = useState<string[]>([]);

  // Store initial values for change detection
  const [initialValues, setInitialValues] = useState<{
    formValues: Record<string, string>;
    fieldSettings: Record<string, boolean>;
    confidenceThreshold: number | null;
    clearedSecrets: string[];
  } | null>(null);

  // Secret fields with a saved value. The server never sends a secret back,
  // only ConfigSecretMask, so these fields start empty: whatever the admin
  // types replaces the saved value, and an empty field leaves it alone.
  const savedSecrets = useMemo(() => {
    const keys = new Set<string>();
    if (!data) return keys;
    for (const [key, field] of Object.entries(data.schema)) {
      if (field.secret && data.values[key] === ConfigSecretMask) {
        keys.add(key);
      }
    }
    return keys;
  }, [data]);

  const initializedRef = useRef(false);
  const lastDataUpdatedAtRef = useRef(0);

  // The draft and the snapshot it started from, read by the refetch below
  // without making every keystroke a dependency of it.
  const draftRef = useRef<{
    formValues: Record<string, string>;
    fieldSettings: Record<string, boolean>;
    confidenceThreshold: number | null;
    clearedSecrets: string[];
    initialValues: typeof initialValues;
  } | null>(null);
  useEffect(() => {
    draftRef.current = {
      formValues,
      fieldSettings,
      confidenceThreshold,
      clearedSecrets,
      initialValues,
    };
  });

  // Initialize form values from fetched data. Re-initialize whenever the
  // server returns fresh data (new dataUpdatedAt) to pick up saved values,
  // keeping whatever the admin has edited: a save, reload, or update
  // refetches while the form may hold unsaved changes.
  useEffect(() => {
    if (!data) return;

    if (
      initializedRef.current &&
      dataUpdatedAt <= lastDataUpdatedAtRef.current
    ) {
      return;
    }

    initializedRef.current = true;
    lastDataUpdatedAtRef.current = dataUpdatedAt;

    const initial: Record<string, string> = {};
    for (const [key, field] of Object.entries(data.schema)) {
      const value = data.values[key];
      if (field.secret && value === ConfigSecretMask) {
        initial[key] = "";
      } else if (value !== undefined && value !== null) {
        initial[key] = String(value);
      } else if (field.default !== undefined && field.default !== null) {
        initial[key] = String(field.default);
      } else {
        initial[key] = field.type === "boolean" ? "false" : "";
      }
    }
    const initialFieldSettings = data.fieldSettings ?? {};

    // API returns 0-1, convert to percentage for display.
    const threshold =
      data.confidence_threshold != null
        ? Math.round(data.confidence_threshold * 100)
        : null;

    // The server's values win only where the draft still matches the
    // snapshot it started from. The snapshot becomes the server's values,
    // so kept edits still count as unsaved changes.
    const draft = draftRef.current;
    const base = draft?.initialValues;
    if (draft && base) {
      setFormValues(
        keepEdits(
          initial,
          draft.formValues,
          base.formValues,
          Object.keys(initial),
        ),
      );
      setFieldSettings(
        keepEdits(
          initialFieldSettings,
          draft.fieldSettings,
          base.fieldSettings,
          Object.keys({ ...draft.fieldSettings, ...base.fieldSettings }),
        ),
      );
      setConfidenceThreshold(
        draft.confidenceThreshold !== base.confidenceThreshold
          ? draft.confidenceThreshold
          : threshold,
      );
      setClearedSecrets(
        draft.clearedSecrets.filter(
          (key) =>
            !base.clearedSecrets.includes(key) &&
            data.schema[key]?.secret &&
            data.values[key] === ConfigSecretMask,
        ),
      );
    } else {
      setFormValues(initial);
      setFieldSettings(initialFieldSettings);
      setConfidenceThreshold(threshold);
      setClearedSecrets([]);
    }

    setInitialValues({
      formValues: { ...initial },
      fieldSettings: { ...initialFieldSettings },
      confidenceThreshold: threshold,
      clearedSecrets: [],
    });
  }, [data, dataUpdatedAt]);

  // One switch per field group (the series members share one).
  const fieldRows = useMemo(
    () => fieldSettingRows(data?.declaredFields ?? []),
    [data?.declaredFields],
  );

  // Compute hasChanges by comparing current values to initial values. Field
  // switches compare by what each switch shows, so a group toggled back to
  // its saved state is clean even when its saved members disagreed.
  const hasChanges = useMemo(() => {
    if (!initialValues) return false;
    return (
      !equal(formValues, initialValues.formValues) ||
      fieldRows.some(
        (row) =>
          isFieldGroupEnabled(row.fields, fieldSettings) !==
          isFieldGroupEnabled(row.fields, initialValues.fieldSettings),
      ) ||
      confidenceThreshold !== initialValues.confidenceThreshold ||
      !equal(clearedSecrets, initialValues.clearedSecrets)
    );
  }, [
    formValues,
    fieldSettings,
    confidenceThreshold,
    clearedSecrets,
    initialValues,
    fieldRows,
  ]);

  // Notify parent of dirty state
  useEffect(() => {
    onDirtyChange?.(hasChanges);
  }, [hasChanges, onDirtyChange]);

  const handleFieldToggle = (fields: string[], enabled: boolean) => {
    setFieldSettings((prev) => setFieldGroup(prev, fields, enabled));
  };

  const handleSave = async () => {
    if (!data) return;

    // Build config payload. A saved secret left empty keeps its value
    // unless the admin cleared it, which also emptied the field.
    const config: Record<string, string> = {};
    for (const key of Object.keys(data.schema)) {
      const value = formValues[key] ?? "";
      if (savedSecrets.has(key) && value === "") {
        if (clearedSecrets.includes(key)) {
          config[key] = "";
        }
        continue;
      }
      config[key] = value;
    }

    // Compute which switches actually changed, writing every field a
    // changed switch covers.
    const changedFields: Record<string, boolean> = {};
    for (const row of fieldRows) {
      const original = isFieldGroupEnabled(
        row.fields,
        data.fieldSettings ?? {},
      );
      const current = isFieldGroupEnabled(row.fields, fieldSettings);
      if (original !== current) {
        for (const field of row.fields) {
          changedFields[field] = current;
        }
      }
    }

    // Await both mutations so initialValues is only reset when both succeed.
    // Otherwise a failed field-settings save would silently clear the dirty
    // state and the user could navigate away thinking everything persisted.
    try {
      await Promise.all([
        saveConfig.mutateAsync({
          scope,
          id,
          config,
          confidence_threshold:
            confidenceThreshold != null ? confidenceThreshold / 100 : undefined,
          clear_confidence_threshold:
            confidenceThreshold == null ? true : undefined,
        }),
        Object.keys(changedFields).length > 0
          ? saveFieldSettings.mutateAsync({ scope, id, fields: changedFields })
          : undefined,
      ]);

      toast.success("Plugin configuration saved.");
      setInitialValues({
        formValues: { ...formValues },
        fieldSettings: { ...fieldSettings },
        confidenceThreshold,
        clearedSecrets,
      });
    } catch (err) {
      toastRequestError(err, "Failed to save configuration");
    }
  };

  const toggleClearedSecret = (key: string, cleared: boolean) => {
    if (cleared) {
      setFormValues((prev) => ({ ...prev, [key]: "" }));
    }
    setClearedSecrets((prev) =>
      cleared ? [...prev, key].sort() : prev.filter((k) => k !== key),
    );
  };

  const renderField = (key: string, field: ConfigField) => {
    const value = formValues[key] ?? "";
    const fieldId = `plugin-config-${key}`;
    const isSavedSecret = savedSecrets.has(key);
    const isCleared = clearedSecrets.includes(key);
    const secretNoteId = `${fieldId}-secret`;
    const descriptionId = `${fieldId}-description`;
    const describedBy =
      [isSavedSecret && secretNoteId, field.description && descriptionId]
        .filter(Boolean)
        .join(" ") || undefined;

    const handleChange = (newValue: string) => {
      setFormValues((prev) => ({ ...prev, [key]: newValue }));
      if (isCleared && newValue !== "") {
        toggleClearedSecret(key, false);
      }
    };

    return (
      <div className="space-y-2" key={key}>
        <div className="flex items-center justify-between gap-2">
          <Label htmlFor={fieldId}>
            {field.label}
            {field.required && <span className="ml-1 text-destructive">*</span>}
          </Label>
          {isSavedSecret && canWrite && (
            <Button
              aria-label={`${isCleared ? "Keep" : "Clear"} saved value for ${field.label}`}
              className={
                isCleared
                  ? "text-xs font-normal text-muted-foreground hover:no-underline"
                  : "text-xs font-normal text-muted-foreground hover:text-destructive hover:no-underline"
              }
              onClick={() => toggleClearedSecret(key, !isCleared)}
              variant="link"
            >
              {isCleared ? "Keep saved value" : "Clear saved value"}
            </Button>
          )}
        </div>

        {field.type === "boolean" ? (
          <div className="flex items-center gap-2">
            <Switch
              aria-describedby={describedBy}
              checked={value === "true"}
              disabled={!canWrite}
              id={fieldId}
              onCheckedChange={(checked) =>
                handleChange(checked ? "true" : "false")
              }
            />
            {/* A saved secret's state is hidden until the admin sets it. */}
            {!(isSavedSecret && value === "") && (
              <span className="text-sm text-muted-foreground">
                {value === "true" ? "Enabled" : "Disabled"}
              </span>
            )}
          </div>
        ) : field.type === "select" ? (
          <Select
            disabled={!canWrite}
            onValueChange={handleChange}
            value={value}
          >
            <SelectTrigger aria-describedby={describedBy} id={fieldId}>
              <SelectValue placeholder="Select..." />
            </SelectTrigger>
            <SelectContent>
              {field.options?.map((opt) => (
                <SelectItem key={opt.value} value={opt.value}>
                  {opt.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        ) : field.type === "textarea" ? (
          <Textarea
            aria-describedby={describedBy}
            disabled={!canWrite}
            id={fieldId}
            onChange={(e) => handleChange(e.target.value)}
            rows={4}
            value={value}
          />
        ) : field.type === "number" ? (
          <Input
            aria-describedby={describedBy}
            disabled={!canWrite}
            id={fieldId}
            max={field.max ?? undefined}
            min={field.min ?? undefined}
            onChange={(e) => handleChange(e.target.value)}
            type="number"
            value={value}
          />
        ) : (
          <Input
            aria-describedby={describedBy}
            disabled={!canWrite}
            id={fieldId}
            onChange={(e) => handleChange(e.target.value)}
            type={field.secret ? "password" : "text"}
            value={value}
          />
        )}

        {isSavedSecret && (
          <p className="text-xs text-muted-foreground" id={secretNoteId}>
            {isCleared
              ? "The saved value will be removed when you save."
              : canWrite
                ? "A value is saved and hidden. Anything you enter here replaces it."
                : "A value is saved and hidden."}
          </p>
        )}
        {field.description && (
          <p className="text-xs text-muted-foreground" id={descriptionId}>
            {field.description}
          </p>
        )}
      </div>
    );
  };

  const hasSchema = data && Object.keys(data.schema).length > 0;
  const hasDeclaredFields =
    data?.declaredFields && data.declaredFields.length > 0;

  return (
    <section className="space-y-4 rounded-md border border-border p-4 md:p-6">
      <h2 className="text-lg font-semibold">Configuration</h2>
      {!canWrite && <ReadOnlyNotice />}

      {isLoading ? (
        <LoadingSpinner />
      ) : hasSchema ? (
        <div className="space-y-4">
          {Object.entries(data!.schema).map(([key, field]) =>
            renderField(key, field),
          )}
        </div>
      ) : !hasDeclaredFields ? (
        <p className="py-4 text-center text-sm text-muted-foreground">
          This plugin has no configuration options.
        </p>
      ) : null}

      {hasDeclaredFields && (
        <>
          <div>
            <Label className="text-base" id={metadataFieldsLabelId}>
              Metadata Fields
            </Label>
            <p className="mt-1 text-xs text-muted-foreground">
              Choose which fields this plugin can set during enrichment.
            </p>
          </div>
          <div
            aria-labelledby={metadataFieldsLabelId}
            className="space-y-3"
            role="group"
          >
            {fieldRows.map((row) => (
              <div className="flex items-center justify-between" key={row.key}>
                <span className="text-sm" id={`plugin-field-${row.key}`}>
                  {row.label}
                </span>
                <Switch
                  aria-labelledby={`plugin-field-${row.key}`}
                  checked={isFieldGroupEnabled(row.fields, fieldSettings)}
                  disabled={!canWrite}
                  onCheckedChange={(checked) =>
                    handleFieldToggle(row.fields, checked)
                  }
                />
              </div>
            ))}
          </div>

          {/* Confidence threshold - only for enricher plugins */}
          <div className="space-y-2">
            <Label htmlFor="plugin-confidence-threshold">
              Confidence threshold
            </Label>
            <p className="text-xs text-muted-foreground">
              Scans skip this plugin&apos;s results below this score, and fill
              each file from the most confident result that remains across your
              plugins. Leave empty to use the server&apos;s confidence
              threshold.
            </p>
            <div className="flex items-center gap-2">
              <Input
                className="w-24"
                disabled={!canWrite}
                id="plugin-confidence-threshold"
                max={100}
                min={0}
                onChange={(e) => {
                  const val = e.target.value;
                  setConfidenceThreshold(val === "" ? null : Number(val));
                }}
                placeholder="85"
                type="number"
                value={confidenceThreshold ?? ""}
              />
              <span className="text-sm text-muted-foreground">%</span>
            </div>
          </div>
        </>
      )}

      {canWrite && (
        <div className="flex justify-end pt-2">
          <Button
            disabled={
              isLoading ||
              saveConfig.isPending ||
              saveFieldSettings.isPending ||
              !data ||
              (!hasSchema && !hasDeclaredFields)
            }
            onClick={handleSave}
          >
            {saveConfig.isPending || saveFieldSettings.isPending ? (
              <>
                <Loader2 className="mr-2 h-4 w-4 animate-spin" />
                Saving...
              </>
            ) : (
              "Save"
            )}
          </Button>
        </div>
      )}
    </section>
  );
};
