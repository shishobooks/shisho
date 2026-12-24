interface RoleDescriptionProps {
  description?: string | null;
  /** Lets the role's control name this text as its description. */
  id: string;
}

/**
 * What a role allows, in the same words wherever a role is shown or chosen.
 * A role without one renders nothing, so it leaves no gap. It's a span so
 * it can sit inside a button.
 */
const RoleDescription = ({ description, id }: RoleDescriptionProps) => {
  if (!description) return null;
  return (
    <span className="block text-xs text-muted-foreground break-words" id={id}>
      {description}
    </span>
  );
};

export default RoleDescription;
