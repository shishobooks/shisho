import { Label } from "@/components/ui/label";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";

export interface Choice<T extends string> {
  value: T;
  label: string;
  description: string;
}

interface ChoiceGroupProps<T extends string> {
  id: string;
  label: string;
  choices: Choice<T>[];
  value: T | "";
  onChange: (value: T) => void;
  disabled?: boolean;
  inline?: boolean;
}

// ChoiceGroup is one question a change needs answered, as radio cards.
export const ChoiceGroup = <T extends string>({
  id,
  label,
  choices,
  value,
  onChange,
  disabled,
  inline,
}: ChoiceGroupProps<T>) => (
  <div className="space-y-2">
    <p className="text-sm font-medium" id={`${id}-label`}>
      {label}
    </p>
    <RadioGroup
      aria-labelledby={`${id}-label`}
      className={inline ? "md:grid-flow-col md:auto-cols-fr" : undefined}
      disabled={disabled}
      onValueChange={(next) => onChange(next as T)}
      value={value}
    >
      {choices.map((choice) => (
        <Label
          className="flex cursor-pointer items-start gap-3 rounded-md border p-3 has-[[data-state=checked]]:border-primary"
          htmlFor={`${id}-${choice.value}`}
          key={choice.value}
        >
          <RadioGroupItem
            className="mt-0.5"
            id={`${id}-${choice.value}`}
            value={choice.value}
          />
          <div className="space-y-0.5">
            <div className="text-sm font-medium leading-none">
              {choice.label}
            </div>
            <div className="text-xs font-normal text-muted-foreground">
              {choice.description}
            </div>
          </div>
        </Label>
      ))}
    </RadioGroup>
  </div>
);
