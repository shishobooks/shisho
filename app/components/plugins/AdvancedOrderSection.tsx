import { ArrowDown, ArrowUp, ListOrdered, Loader2 } from "lucide-react";
import { useEffect, useState } from "react";
import { toast } from "sonner";

import LoadingSpinner from "@/components/library/LoadingSpinner";
import QueryError from "@/components/library/QueryError";
import ReadOnlyNotice from "@/components/library/ReadOnlyNotice";
import { pluginControlNames } from "@/components/plugins/pluginControlNames";
import { PluginModeSelect } from "@/components/plugins/PluginModeSelect";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  useAllPluginOrders,
  usePluginOrder,
  usePluginsInstalled,
  useSetPluginOrder,
  type PluginHookType,
  type PluginMode,
  type PluginOrder,
} from "@/hooks/queries/plugins";
import { useCan } from "@/hooks/useCan";
import { toastRequestError } from "@/libraries/api";
import { cn } from "@/libraries/utils";

const HOOK_TYPES: { label: string; value: PluginHookType }[] = [
  { label: "Metadata Enricher", value: "metadataEnricher" },
  { label: "File Parser", value: "fileParser" },
  { label: "Input Converter", value: "inputConverter" },
];

export const AdvancedOrderSection = () => {
  const canWrite = useCan("config:write");
  const [selectedHookType, setSelectedHookType] =
    useState<PluginHookType>("metadataEnricher");
  const [hasAutoSelected, setHasAutoSelected] = useState(false);
  const orderQuery = usePluginOrder(selectedHookType);
  const { data: order, isLoading } = orderQuery;
  const setPluginOrder = useSetPluginOrder();
  const { data: plugins } = usePluginsInstalled();

  // Prefetch all hook type orders to find the first non-empty one
  const allOrders = useAllPluginOrders(HOOK_TYPES.map((ht) => ht.value));
  const firstNonEmptyHookType = allOrders.every((q) => q.isSuccess)
    ? (HOOK_TYPES.find((_, i) => (allOrders[i].data?.length ?? 0) > 0)?.value ??
      null)
    : undefined; // undefined = still loading, null = all empty

  // Auto-select the first non-empty hook type once data loads
  useEffect(() => {
    if (hasAutoSelected || firstNonEmptyHookType === undefined) return;
    if (firstNonEmptyHookType) {
      setSelectedHookType(firstNonEmptyHookType);
    }
    setHasAutoSelected(true);
  }, [firstNonEmptyHookType, hasAutoSelected]);

  const [localOrder, setLocalOrder] = useState<PluginOrder[] | null>(null);

  // Sync local order with fetched data
  const displayOrder = localOrder ?? order ?? [];

  const hasOrderChanged =
    localOrder !== null &&
    (localOrder.length !== (order?.length ?? 0) ||
      localOrder.some(
        (item, i) =>
          item.scope !== order?.[i]?.scope ||
          item.plugin_id !== order?.[i]?.plugin_id ||
          item.mode !== order?.[i]?.mode,
      ));

  const handleMove = (index: number, direction: "up" | "down") => {
    const newOrder = [...displayOrder];
    const targetIndex = direction === "up" ? index - 1 : index + 1;
    if (targetIndex < 0 || targetIndex >= newOrder.length) return;
    [newOrder[index], newOrder[targetIndex]] = [
      newOrder[targetIndex],
      newOrder[index],
    ];
    setLocalOrder(newOrder);
  };

  const handleModeChange = (index: number, mode: PluginMode) => {
    const newOrder = [...displayOrder];
    newOrder[index] = { ...newOrder[index], mode };
    setLocalOrder(newOrder);
  };

  const handleSave = () => {
    setPluginOrder.mutate(
      {
        hookType: selectedHookType,
        order: displayOrder.map((o) => ({
          scope: o.scope,
          id: o.plugin_id,
          mode: o.mode,
        })),
      },
      {
        onSuccess: () => {
          setLocalOrder(null);
          toast.success("Plugin order saved.");
        },
        onError: (err) => {
          toastRequestError(err, "Failed to save order");
        },
      },
    );
  };

  const getPluginName = (scope: string, pluginId: string) => {
    const plugin = plugins?.find((p) => p.scope === scope && p.id === pluginId);
    return plugin?.name ?? `${scope}/${pluginId}`;
  };

  const controlNames = pluginControlNames(
    displayOrder.map((item) => ({
      id: item.plugin_id,
      name: getPluginName(item.scope, item.plugin_id),
      scope: item.scope,
    })),
  );

  if (isLoading) return <LoadingSpinner />;
  if (orderQuery.error && !order) {
    return (
      <QueryError fallback="Failed to load plugin order" query={orderQuery} />
    );
  }

  return (
    <div className="space-y-4">
      {!canWrite && <ReadOnlyNotice />}
      <div className="flex items-center gap-4">
        <Label className="text-sm" htmlFor="hook-type-select">
          Hook Type
        </Label>
        <Select
          onValueChange={(value) => {
            setSelectedHookType(value as PluginHookType);
            setLocalOrder(null);
          }}
          value={selectedHookType}
        >
          <SelectTrigger className="w-[200px]" id="hook-type-select">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {HOOK_TYPES.map((ht) => (
              <SelectItem key={ht.value} value={ht.value}>
                {ht.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>

      {displayOrder.length === 0 ? (
        <div className="py-8 text-center">
          <ListOrdered
            aria-hidden="true"
            className="mx-auto mb-3 h-8 w-8 text-muted-foreground"
          />
          <p className="text-sm text-muted-foreground">
            No plugins registered for this hook type.
          </p>
        </div>
      ) : (
        <div className="space-y-2">
          {displayOrder.map((item, index) => {
            const pluginName = getPluginName(item.scope, item.plugin_id);
            const controlName = controlNames[index];
            return (
              <div
                className={cn(
                  "flex flex-wrap items-center gap-x-3 gap-y-2 rounded-md border p-3",
                  item.mode === "disabled"
                    ? "border-border/50 opacity-60"
                    : item.mode === "manual_only"
                      ? "border-border/70 opacity-80"
                      : "border-border",
                )}
                key={`${item.scope}/${item.plugin_id}`}
              >
                <div className="flex w-full min-w-0 flex-wrap items-center gap-x-3 gap-y-1 sm:w-auto sm:flex-auto">
                  <span className="font-mono text-xs text-muted-foreground">
                    {index + 1}
                  </span>
                  <span className="min-w-0 break-words text-sm">
                    {pluginName}
                  </span>
                  <Badge
                    className="max-w-full whitespace-normal break-all"
                    variant="secondary"
                  >
                    {item.scope}
                  </Badge>
                </div>
                {/* On phones the controls take the line below the name, and
                    the select's label wraps rather than being cut off. A role
                    that can't change the order sees the select disabled. */}
                <div className="ml-auto flex min-w-0 flex-1 items-center gap-1 sm:flex-none">
                  <PluginModeSelect
                    ariaLabel={`When ${controlName} runs`}
                    disabled={!canWrite}
                    isMetadataEnricher={selectedHookType === "metadataEnricher"}
                    onChange={(mode) => handleModeChange(index, mode)}
                    value={item.mode}
                  />
                  {canWrite && (
                    <>
                      <Button
                        aria-label={`Move ${controlName} up`}
                        disabled={index === 0}
                        onClick={() => handleMove(index, "up")}
                        size="sm"
                        variant="ghost"
                      >
                        <ArrowUp aria-hidden="true" className="h-4 w-4" />
                      </Button>
                      <Button
                        aria-label={`Move ${controlName} down`}
                        disabled={index === displayOrder.length - 1}
                        onClick={() => handleMove(index, "down")}
                        size="sm"
                        variant="ghost"
                      >
                        <ArrowDown aria-hidden="true" className="h-4 w-4" />
                      </Button>
                    </>
                  )}
                </div>
              </div>
            );
          })}
        </div>
      )}

      {canWrite && displayOrder.length > 0 && (
        <Button
          disabled={!hasOrderChanged || setPluginOrder.isPending}
          onClick={handleSave}
          size="sm"
        >
          {setPluginOrder.isPending ? (
            <>
              <Loader2
                aria-hidden="true"
                className="mr-2 h-4 w-4 animate-spin"
              />
              Saving...
            </>
          ) : (
            "Save Order"
          )}
        </Button>
      )}
    </div>
  );
};
