import { Label } from "@/components/ui/label";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import RoleDescription from "@/components/users/RoleDescription";
import type { Role } from "@/types";
import { sortRoles } from "@/utils/roles";

interface RoleRadioGroupProps {
  /** Prefixes element ids, so two groups on one page don't collide. */
  idPrefix: string;
  roles: Role[];
  value: number | null;
  onChange: (roleId: number) => void;
  disabled?: boolean;
}

/**
 * The role choice for adding or editing a user, with each role's
 * description under its name.
 */
const RoleRadioGroup = ({
  idPrefix,
  roles,
  value,
  onChange,
  disabled,
}: RoleRadioGroupProps) => (
  <div className="space-y-2">
    <Label id={`${idPrefix}-select-role-label`}>Select Role</Label>
    <RadioGroup
      aria-labelledby={`${idPrefix}-select-role-label`}
      disabled={disabled}
      name={`${idPrefix}-role`}
      onValueChange={(role) => onChange(Number(role))}
      value={value === null ? "" : String(value)}
    >
      {sortRoles(roles).map((role) => {
        const id = `${idPrefix}-role-${role.id}`;
        const descriptionId = `${id}-description`;
        const nameId = `${id}-name`;
        // The label wraps the description too, so clicking anywhere on the
        // role picks it. The radio is still named by the role's name alone,
        // with the description as its description.
        return (
          <div className="flex items-start space-x-2" key={role.id}>
            <RadioGroupItem
              aria-describedby={role.description ? descriptionId : undefined}
              aria-labelledby={nameId}
              className="mt-0.5"
              id={id}
              value={String(role.id)}
            />
            <Label
              className="min-w-0 space-y-0.5 cursor-pointer"
              htmlFor={id}
              variant="unstyled"
            >
              <span className="block text-sm wrap-anywhere" id={nameId}>
                {role.name}
                {role.is_system && (
                  <>
                    {" "}
                    <span className="text-muted-foreground">(system)</span>
                  </>
                )}
              </span>
              <RoleDescription
                description={role.description}
                id={descriptionId}
              />
            </Label>
          </div>
        );
      })}
    </RadioGroup>
  </div>
);

export default RoleRadioGroup;
