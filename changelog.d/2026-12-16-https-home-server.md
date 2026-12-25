### Security

- **Every machine's web port speaks HTTPS.** Port 8088 now answers HTTPS with a certificate
  from the home's own cluster CA, covering its LAN addresses and its `.local` name, and issued
  again when they change; nodes keep one too. Settings → Account shows **This home's code**,
  which the apps will ask you to compare when you add the home. Plain HTTP from another device
  is no longer served: a browser is sent to the same address over HTTPS, and apps released
  before HTTPS are asked to update. Only public files stay on plain HTTP (the home's
  certificate and code, how apps find it, and the guide and lineup Plex reads). The machine
  itself and a proxy that ended HTTPS are served as before. The Samsung, LG and Roku apps reach
  a home over the network only by its HTTPS name, which a home linked to Maktaba Cloud has.
