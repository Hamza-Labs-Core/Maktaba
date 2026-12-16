### Security

- **Every machine's web port speaks HTTPS.** Port 8088 now answers HTTPS with a certificate
  from the home's own cluster CA, covering its LAN addresses and its `.local` name, and issued
  again when they change; nodes keep one too. Settings → Account shows **This home's code**,
  which the apps will ask you to compare when you add the home. Plain HTTP from another device
  now gets a page that leads to HTTPS, plus the API and streams for apps released before HTTPS
  while `lan_http` (Settings → Rules → Cluster link) is `apps`; set it to `off` to refuse
  them. The machine itself and a proxy that ended HTTPS are served as before.
