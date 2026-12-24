import { Loader2, Trash2 } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { toast } from "sonner";

import PermissionMatrix from "@/components/library/PermissionMatrix";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/confirm-dialog";
import {
  DialogBody,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { FormDialog } from "@/components/ui/form-dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import {
  useCreateRole,
  useDeleteRole,
  useUpdateRole,
} from "@/hooks/queries/users";
import { useFormDialogClose } from "@/hooks/useFormDialogClose";
import { toastRequestError } from "@/libraries/api";
import {
  MaxRoleDescriptionLength,
  type PermissionInput,
  type Role,
} from "@/types";
import { samePermissions } from "@/utils/roles";

interface RoleDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  role?: Role | null; // null for create mode, Role for edit mode
}

const RoleDialog = ({ open, onOpenChange, role }: RoleDialogProps) => {
  const isEditMode = Boolean(role);
  const isSystem = role?.is_system ?? false;

  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [permissions, setPermissions] = useState<PermissionInput[]>([]);
  const [deleteConfirmOpen, setDeleteConfirmOpen] = useState(false);

  const createRoleMutation = useCreateRole();
  const updateRoleMutation = useUpdateRole();
  const deleteRoleMutation = useDeleteRole();

  // Store initial values for change detection
  const [initialValues, setInitialValues] = useState<{
    name: string;
    description: string;
    permissions: PermissionInput[];
  } | null>(null);

  // Counts each opening, so a save that finishes after the dialog was
  // closed and opened again leaves the new opening's snapshot alone.
  const openingRef = useRef(0);

  // Track previous open state to detect open transitions.
  // Start with false so that if dialog starts open, we detect it as "just opened".
  const prevOpenRef = useRef(false);

  // Initialize form only when dialog opens (closed->open transition)
  // This preserves user edits when props change while dialog is open
  useEffect(() => {
    const justOpened = open && !prevOpenRef.current;
    prevOpenRef.current = open;

    // Only initialize when dialog just opened, not on every prop change
    if (!justOpened) return;
    openingRef.current += 1;

    if (role) {
      const initialName = role.name;
      const initialDescription = role.description ?? "";
      const initialPermissions =
        role.permissions?.map((p) => ({
          resource: p.resource,
          operation: p.operation,
        })) ?? [];

      setName(initialName);
      setDescription(initialDescription);
      setPermissions(initialPermissions);

      // Store initial values for comparison
      setInitialValues({
        name: initialName,
        description: initialDescription,
        permissions: initialPermissions,
      });
    } else {
      setName("");
      setDescription("");
      setPermissions([]);
      setInitialValues({
        name: "",
        description: "",
        permissions: [],
      });
    }
  }, [role, open]);

  // Compute hasChanges by comparing current values to initial values
  // This works for both create mode (initialValues = { name: "", permissions: [] })
  // and edit mode (initialValues = role data)
  const hasChanges = useMemo(() => {
    if (!initialValues) return false;
    return (
      name !== initialValues.name ||
      description !== initialValues.description ||
      !samePermissions(permissions, initialValues.permissions)
    );
  }, [name, description, permissions, initialValues]);

  const { requestClose } = useFormDialogClose(open, onOpenChange, hasChanges);

  const handleSave = async () => {
    if (!name.trim()) {
      toast.error("Role name is required");
      return;
    }

    const opening = openingRef.current;
    try {
      if (isEditMode && role) {
        await updateRoleMutation.mutateAsync({
          id: role.id,
          payload: {
            name: name !== role.name ? name : undefined,
            // Only what changed since the dialog opened, so saving one
            // field never writes back another admin's newer edit.
            description:
              description !== initialValues?.description
                ? description
                : undefined,
            permissions:
              initialValues &&
              samePermissions(permissions, initialValues.permissions)
                ? undefined
                : permissions,
          },
        });
        toast.success("Role updated successfully");
      } else {
        await createRoleMutation.mutateAsync({
          name,
          description,
          permissions,
        });
        toast.success("Role created successfully");
      }
      if (opening !== openingRef.current) return;
      // Reset initial values so hasChanges becomes false, then close via effect
      setInitialValues({
        name,
        description,
        permissions: [...permissions],
      });
      requestClose();
    } catch (error) {
      toastRequestError(
        error,
        isEditMode ? "Failed to update role" : "Failed to create role",
      );
    }
  };

  const handleDelete = async () => {
    if (!role) return;

    try {
      await deleteRoleMutation.mutateAsync(role.id);
      toast.success("Role deleted successfully");
      setDeleteConfirmOpen(false);
      // Reset form state and initial values so hasChanges becomes false, then close
      setName("");
      setDescription("");
      setPermissions([]);
      setInitialValues({ name: "", description: "", permissions: [] });
      requestClose();
    } catch (error) {
      toastRequestError(error, "Failed to delete role");
    }
  };

  const isPending =
    createRoleMutation.isPending ||
    updateRoleMutation.isPending ||
    deleteRoleMutation.isPending;

  return (
    <>
      <FormDialog
        hasChanges={hasChanges}
        onOpenChange={onOpenChange}
        open={open}
      >
        <DialogContent className="max-w-3xl">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              {isEditMode ? "Edit Role" : "Create Role"}
              {isSystem && <Badge variant="secondary">System</Badge>}
            </DialogTitle>
            <DialogDescription>
              {isSystem
                ? "System roles cannot be renamed or deleted, but you can change their description and permissions."
                : isEditMode
                  ? "Update the role name, description, and permissions."
                  : "Create a new role with a description and custom permissions."}
            </DialogDescription>
          </DialogHeader>

          <DialogBody className="space-y-6">
            {/* Role Name */}
            <div className="space-y-2">
              <Label htmlFor="role-name">Name</Label>
              <Input
                disabled={isSystem}
                id="role-name"
                onChange={(e) => setName(e.target.value)}
                placeholder="Enter role name"
                value={name}
              />
            </div>

            <div className="space-y-2">
              <Label htmlFor="role-description">Description</Label>
              {/* Grows to fit, so a long description shows whole; browsers
                  without field-sizing keep three rows. */}
              <Textarea
                className="field-sizing-content"
                id="role-description"
                maxLength={MaxRoleDescriptionLength}
                // One line wherever it's shown, so Enter adds a space.
                onChange={(e) =>
                  setDescription(e.target.value.replace(/\s*\n\s*/g, " "))
                }
                placeholder="What this role allows (optional)"
                rows={3}
                value={description}
              />
              <p className="text-xs text-muted-foreground">
                Shown wherever someone chooses a role, so they know which to
                pick.
              </p>
            </div>

            {/* Permissions Matrix */}
            <div className="space-y-2">
              <Label>Permissions</Label>
              <p className="text-xs text-muted-foreground mb-2">
                Select which resources this role can read or write. Use the row
                and column checkboxes to toggle all permissions for a resource
                or operation.
              </p>
              <PermissionMatrix
                onChange={setPermissions}
                permissions={permissions}
              />
            </div>
          </DialogBody>

          <DialogFooter>
            {isEditMode && !isSystem && (
              <Button
                className="mr-auto"
                disabled={isPending}
                onClick={() => setDeleteConfirmOpen(true)}
                size="sm"
                variant="destructive"
              >
                <Trash2 className="mr-2 h-3.5 w-3.5" />
                Delete Role
              </Button>
            )}
            <Button
              disabled={isPending}
              onClick={() => onOpenChange(false)}
              size="sm"
              variant="outline"
            >
              Cancel
            </Button>
            <Button disabled={isPending} onClick={handleSave} size="sm">
              {isPending ? (
                <>
                  <Loader2 className="mr-2 h-3.5 w-3.5 animate-spin" />
                  {isEditMode ? "Saving..." : "Creating..."}
                </>
              ) : isEditMode ? (
                "Save Changes"
              ) : (
                "Create Role"
              )}
            </Button>
          </DialogFooter>
        </DialogContent>
      </FormDialog>

      <ConfirmDialog
        confirmLabel="Delete"
        description={`Are you sure you want to delete the role "${role?.name}"? This action cannot be undone. Users assigned to this role will need to be reassigned.`}
        isPending={deleteRoleMutation.isPending}
        onConfirm={handleDelete}
        onOpenChange={setDeleteConfirmOpen}
        open={deleteConfirmOpen}
        title="Delete Role"
      />
    </>
  );
};

export default RoleDialog;
