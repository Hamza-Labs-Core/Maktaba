# A machine reaches the home through another device

When a joined machine's connections reach the home through another device instead of directly, its card on [Machines](/admin/machines) says so, with what to change. Only administrators see it.

## What it is {#what-it-is}

Every joined machine talks to the home all the time: its copy of the home's database, its jobs, its media. On a home network these connections should go straight from the machine to the home.

Sometimes another device sits in the way. A router, a NAS or a VPN app takes the machine's traffic for the home and sends it on with its own address. The home then sees that device's address instead of the machine's. Everything still works, but slowly: a large copy of the database and every video go through that device, and they stop whenever it stalls.

Maktaba compares two things:

- where the home sees the machine's connections come from;
- the addresses the machine says it has, and the address its system uses to reach the home.

When the home sees an address that is not one of the machine's own, the card says **reaches the home through …, not directly**. Maktaba does not guess which device it is or why. When the machine itself can tell that a Tailscale subnet route takes its traffic for the home, the card says so and names the fix.

## How to use it {#how-to-use}

### A Tailscale subnet route takes the traffic {#tailscale-subnets}

The card says **sends its traffic for the home into Tailscale** when the machine runs Tailscale, and another device on the same network (often a NAS or a router) advertises that network as a Tailscale subnet. Tailscale on Windows uses such routes by default and prefers them to the local network, so the machine's traffic for the home, a few metres away, goes into Tailscale and comes back through that device.

Change one of these:

1. **On that machine**, turn off **Use Tailscale subnets** in the Tailscale menu, or run `tailscale set --accept-routes=false` in a terminal. Tailscale keeps working for everything else.
2. **Or on the device that advertises the route**, stop advertising the network it shares with the home (in its Tailscale settings, remove that subnet). Do this only if no other device needs that route from outside the house.

Within a minute the machine says its new way to the home, and the card's note goes away.

### Another device forwards the traffic {#other-device}

The card says **reaches the home through …, not directly** with the address the home sees. Look up that address on your router's list of devices to find which device it is. Then check, on the machine:

- a VPN or a network app that sends the home's traffic through another device;
- a second network (Wi-Fi and a cable on different networks) that reaches the home through a router between them.

Once the machine reaches the home directly, the note goes away by itself.

## What the states and messages mean {#states}

- **Reaches the home directly**: nothing to do. No note on the card.
- **Reaches the home through …, not directly**: the home sees another device's address. System health shows it as **Degraded**.
- **Sends its traffic for the home into Tailscale**: a Tailscale subnet route takes it. System health shows it as **Degraded**.
- **Through the cloud relay, as set up**: the machine reaches the home over the internet, on purpose. No note.
- No note at all: the machine runs an older release, is not connected, or the home has not seen its connections yet.

## FAQ {#faq}

### Does this stop the machine working? {#faq-works}

No. Everything keeps working, more slowly and less reliably: copies and media go through the other device.

### Why doesn't Maktaba fix it itself? {#faq-fix}

The fix is on that machine or on the other device, in their own network settings, which Maktaba does not change.

## When something goes wrong {#troubleshooting}

### The note stays after the change {#note-stays}

The machine says its way to the home once a minute, and the home sees its new connections once the old ones end. Connections already open keep their old way until they reconnect: restarting Maktaba on that machine starts them again at once.

### The machine's copy keeps stopping {#copy-stalls}

A copy that goes through another device stops whenever that device stalls. Fix the way to the home first; the copy then catches up by itself. See [Machines](/help/machines).
