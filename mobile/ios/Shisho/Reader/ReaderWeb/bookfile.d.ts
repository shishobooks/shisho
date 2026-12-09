// For the web app's unit test of bookfile.js.
export declare const localFile: (
  url: string,
  size: number,
) => {
  size: number;
  read: (offset: number, length: number) => Promise<Uint8Array>;
};
