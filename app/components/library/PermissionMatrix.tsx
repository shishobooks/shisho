import { Checkbox } from "@/components/ui/checkbox";
import {
  OperationRead,
  OperationWrite,
  ResourceBooks,
  ResourceConfig,
  ResourceJobs,
  ResourceLibraries,
  ResourcePeople,
  ResourceSeries,
  ResourceShares,
  ResourceUploads,
  ResourceUsers,
  type PermissionInput,
} from "@/types";

// Define available operations with display names
const OPERATIONS = [
  { key: OperationRead, label: "Read" },
  { key: OperationWrite, label: "Write" },
] as const;

type Operation = (typeof OPERATIONS)[number]["key"];

// Define available resources with display names. A resource with
// `operations` takes only those: uploading has nothing to read.
const RESOURCES: readonly {
  key: string;
  label: string;
  operations?: readonly Operation[];
}[] = [
  { key: ResourceLibraries, label: "Libraries" },
  { key: ResourceBooks, label: "Books" },
  { key: ResourcePeople, label: "People" },
  { key: ResourceSeries, label: "Series" },
  { key: ResourceUsers, label: "Users" },
  { key: ResourceJobs, label: "Jobs" },
  { key: ResourceConfig, label: "Config" },
  { key: ResourceShares, label: "Shares" },
  { key: ResourceUploads, label: "Uploads", operations: [OperationWrite] },
];

const takes = (resource: string, operation: string) => {
  const ops = RESOURCES.find((r) => r.key === resource)?.operations;
  return !ops || ops.some((op) => op === operation);
};

const operationsOf = (resource: string) =>
  OPERATIONS.filter((op) => takes(resource, op.key));

const resourcesTaking = (operation: string) =>
  RESOURCES.filter((res) => takes(res.key, operation));

interface PermissionMatrixProps {
  permissions: PermissionInput[];
  onChange: (permissions: PermissionInput[]) => void;
  disabled?: boolean;
}

const PermissionMatrix = ({
  permissions,
  onChange,
  disabled = false,
}: PermissionMatrixProps) => {
  // Check if a permission exists
  const hasPermission = (resource: string, operation: string): boolean => {
    return permissions.some(
      (p) => p.resource === resource && p.operation === operation,
    );
  };

  // Toggle a permission
  const togglePermission = (resource: string, operation: string) => {
    if (disabled) return;

    const exists = hasPermission(resource, operation);
    if (exists) {
      // Remove the permission
      onChange(
        permissions.filter(
          (p) => !(p.resource === resource && p.operation === operation),
        ),
      );
    } else {
      // Add the permission
      onChange([...permissions, { resource, operation }]);
    }
  };

  // Toggle all permissions for a resource
  const toggleResource = (resource: string) => {
    if (disabled) return;

    const allChecked = operationsOf(resource).every((op) =>
      hasPermission(resource, op.key),
    );
    if (allChecked) {
      // Remove all permissions for this resource
      onChange(permissions.filter((p) => p.resource !== resource));
    } else {
      // Add all permissions for this resource
      const newPermissions = permissions.filter((p) => p.resource !== resource);
      operationsOf(resource).forEach((op) => {
        newPermissions.push({ resource, operation: op.key });
      });
      onChange(newPermissions);
    }
  };

  // Toggle all permissions for an operation
  const toggleOperation = (operation: string) => {
    if (disabled) return;

    const allChecked = resourcesTaking(operation).every((res) =>
      hasPermission(res.key, operation),
    );
    if (allChecked) {
      // Remove all permissions for this operation
      onChange(permissions.filter((p) => p.operation !== operation));
    } else {
      // Add all permissions for this operation
      const newPermissions = permissions.filter(
        (p) => p.operation !== operation,
      );
      resourcesTaking(operation).forEach((res) => {
        newPermissions.push({ resource: res.key, operation });
      });
      onChange(newPermissions);
    }
  };

  // Check if all permissions for a resource are checked
  const isResourceFullyChecked = (resource: string): boolean => {
    return operationsOf(resource).every((op) =>
      hasPermission(resource, op.key),
    );
  };

  // Check if some (but not all) permissions for a resource are checked
  const isResourcePartiallyChecked = (resource: string): boolean => {
    const ops = operationsOf(resource);
    const count = ops.filter((op) => hasPermission(resource, op.key)).length;
    return count > 0 && count < ops.length;
  };

  // Check if all permissions for an operation are checked
  const isOperationFullyChecked = (operation: string): boolean => {
    return resourcesTaking(operation).every((res) =>
      hasPermission(res.key, operation),
    );
  };

  // Check if some (but not all) permissions for an operation are checked
  const isOperationPartiallyChecked = (operation: string): boolean => {
    const resources = resourcesTaking(operation);
    const count = resources.filter((res) =>
      hasPermission(res.key, operation),
    ).length;
    return count > 0 && count < resources.length;
  };

  return (
    <div className="border border-border rounded-md overflow-hidden">
      <table className="w-full text-sm">
        <thead>
          <tr className="bg-muted/50">
            <th className="text-left font-medium py-3 px-4 border-b border-border">
              Resource
            </th>
            {OPERATIONS.map((op) => (
              <th
                className="text-center font-medium py-3 px-4 border-b border-border w-24"
                key={op.key}
              >
                <div className="flex flex-col items-center gap-1">
                  <span>{op.label}</span>
                  <Checkbox
                    aria-label={`${op.label} all resources`}
                    checked={
                      isOperationPartiallyChecked(op.key)
                        ? "indeterminate"
                        : isOperationFullyChecked(op.key)
                    }
                    disabled={disabled}
                    onCheckedChange={() => toggleOperation(op.key)}
                  />
                </div>
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {RESOURCES.map((resource, index) => (
            <tr
              className={index % 2 === 0 ? "bg-background" : "bg-muted/20"}
              key={resource.key}
            >
              <td className="py-3 px-4 border-b border-border">
                <div className="flex items-center gap-3">
                  <Checkbox
                    aria-label={`All ${resource.label} permissions`}
                    checked={
                      isResourcePartiallyChecked(resource.key)
                        ? "indeterminate"
                        : isResourceFullyChecked(resource.key)
                    }
                    disabled={disabled}
                    onCheckedChange={() => toggleResource(resource.key)}
                  />
                  <span>{resource.label}</span>
                </div>
              </td>
              {OPERATIONS.map((op) => (
                <td
                  className="text-center py-3 px-4 border-b border-border"
                  key={op.key}
                >
                  {takes(resource.key, op.key) && (
                    <Checkbox
                      aria-label={`${op.label} ${resource.label}`}
                      checked={hasPermission(resource.key, op.key)}
                      disabled={disabled}
                      onCheckedChange={() =>
                        togglePermission(resource.key, op.key)
                      }
                    />
                  )}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
};

export default PermissionMatrix;
