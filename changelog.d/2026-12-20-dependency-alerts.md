### Security

- **The developer portal's API reference uses DOMPurify 3.5.1.** It fixes two DOMPurify advisories
  (GHSA-hrxw-jjj6-2g2j, GHSA-qm7q-q8h9-jg8q) in which sanitized text could rebuild a template
  expression. Vite moves to 6.4.6 and 8.3.7 (GHSA-p4f5-76q4-ffq7, a development server open to the
  network could run code), and minimatch, glob and filelock move to their fixed releases.
