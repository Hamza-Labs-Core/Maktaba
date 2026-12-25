// The console's own addresses: the pages console/src/App.tsx and portal/Portal.tsx draw
// (console/test/paths.test.tsx holds the two together). The Worker answers any other address with a
// 404 (web/index.ts), since the console would draw its sign-in card there and call it found.
const CONSOLE_PAGE =
  /^\/(?:signin|signup|verify|link|account(?:\/homes)?|developers(?:\/(?:plugins|submit|keys|prefixes|agreement|submissions(?:\/[\w-]+)?))?)\/?$/;

export const isConsolePage = (path: string): boolean => CONSOLE_PAGE.test(path);
