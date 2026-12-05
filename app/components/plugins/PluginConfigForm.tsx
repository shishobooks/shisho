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
import {
  fieldSettingRows,
  isFieldGroupEnabled,
  setFieldGroup,
} from "@/utils/pluginFieldGroups";

const SECRET_MASK = "***";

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

  // Store initial values for change detection
  const [initialValues, setInitialValues] = useState<{
    formValues: Record<string, string>;
    fieldSettings: Record<string, boolean>;
    confidenceThreshold: number | null;
  } | null>(null);

  const initializedRef = useRef(false);
  const lastDataUpdatedAtRef = useRef(0);

  // Initialize form values from fetched data. Re-initialize whenever the
  // server returns fresh data (new dataUpdatedAt) to pick up saved values.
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
      if (value !== undefined && value !== null) {
        initial[key] = String(value);
      } else if (field.default !== undefined && field.default !== null) {
        initial[key] = String(field.default);
      } else {
        initial[key] = field.type === "boolean" ? "false" : "";
      }
    }
    setFormValues(initial);

    const initialFieldSettings = data.fieldSettings ?? {};
    setFieldSettings(initialFieldSettings);

    // API returns 0-1, convert to percentage for display.
    const threshold =
      data.confidence_threshold != null
        ? Math.round(data.confidence_threshold * 100)
        : null;
    setConfidenceThreshold(threshold);

    setInitialValues({
      formValues: { ...initial },
      fieldSettings: { ...initialFieldSettings },
      confidenceThreshold: threshold,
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
      confidenceThreshold !== initialValues.confidenceThreshold
    );
  }, [
    formValues,
    fieldSettings,
    confidenceThreshold,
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

    // Build config payload, excluding secret fields that still show the mask
    const config: Record<string, string> = {};
    for (const [key, field] of Object.entries(data.schema)) {
      const value = formValues[key] ?? "";
      if (field.secret && value === SECRET_MASK) {
        // Don't include masked secret values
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
      });
    } catch (err) {
      toastRequestError(err, "Failed to save configuration");
    }
  };

  const renderField = (key: string, field: ConfigField) => {
    const value = formValues[key] ?? "";
    const fieldId = `plugin-config-${key}`;

    const handleChange = (newValue: string) => {
      setFormValues((prev) => ({ ...prev, [key]: newValue }));
    };

    return (
      <div className="space-y-2" key={key}>
        <Label htmlFor={fieldId}>
          {field.label}
          {field.required && <span className="ml-1 text-destructive">*</span>}
        </Label>

        {field.type === "boolean" ? (
          <div className="flex items-center gap-2">
            <Switch
              checked={value === "true"}
              disabled={!canWrite}
              id={fieldId}
              onCheckedChange={(checked) =>
                handleChange(checked ? "true" : "false")
              }
            />
            <span className="text-sm text-muted-foreground">
              {value === "true" ? "Enabled" : "Disabled"}
            </span>
          </div>
        ) : field.type === "select" ? (
          <Select
            disabled={!canWrite}
            onValueChange={handleChange}
            value={value}
          >
            <SelectTrigger id={fieldId}>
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
            disabled={!canWrite}
            id={fieldId}
            onChange={(e) => handleChange(e.target.value)}
            rows={4}
            value={value}
          />
        ) : field.type === "number" ? (
          <Input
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
            disabled={!canWrite}
            id={fieldId}
            onChange={(e) => handleChange(e.target.value)}
            type={field.secret ? "password" : "text"}
            value={value}
          />
        )}

        {field.description && (
          <p className="text-xs text-muted-foreground">{field.description}</p>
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
              Auto-identify confidence threshold
            </Label>
            <p className="text-xs text-muted-foreground">
              During automatic scans, results with confidence below this
              threshold will be skipped. Leave empty to use the global default.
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
