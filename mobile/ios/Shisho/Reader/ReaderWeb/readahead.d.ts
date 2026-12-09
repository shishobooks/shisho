// For the web app's unit test of readahead.js.
export declare const stylesheetHrefs: (css: string, base: string) => string[];
export declare const documentHrefs: (text: string, base: string) => string[];
export declare const readAhead: <T>(
  read: (name: string) => Promise<T>,
  limit: number,
) => {
  start: (names: string[]) => void;
  add: (names: string[]) => void;
  take: (name: string) => Promise<T>;
};
