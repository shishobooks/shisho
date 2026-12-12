import { Toaster as Sonner, ToasterProps } from "sonner";

import { useTheme } from "@/components/contexts/Theme/context";

const Toaster = ({ ...props }: ToasterProps) => {
  const { theme } = useTheme();

  return (
    <Sonner
      theme={theme as ToasterProps["theme"]}
      className="toaster group"
      style={
        {
          "--normal-bg": "var(--popover)",
          "--normal-text": "var(--popover-foreground)",
          "--normal-border": "var(--border)",
        } as React.CSSProperties
      }
      {...props}
      // A toast naming a long List or book wraps rather than running out of
      // its box.
      toastOptions={{
        ...props.toastOptions,
        classNames: {
          title: "wrap-anywhere",
          description: "wrap-anywhere",
          ...props.toastOptions?.classNames,
        },
      }}
    />
  );
};

export { Toaster };
