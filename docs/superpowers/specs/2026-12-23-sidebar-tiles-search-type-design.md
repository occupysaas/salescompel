# Sidebar tiles and search by type

Approved by the maintainer on 2026-12-23. For `0.1.0`.

## Why

The sidebar listed every area as a group that opens in place. The maintainer
wants the areas as a cluster of buttons (their own design) with the menu of
the chosen area below, and a search that can be limited to one type of record.

## Sidebar

- Five tiles: Home across the top, then Sales, Service, Marketing and
  Settings in two columns.
- Pressing an area's tile selects it and shows its menu under the tiles. The
  page stays until the person picks an entry. Home opens the home page and
  has no menu.
- The selected tile and the current page's entry are green, with a shade for
  the light and one for the dark theme. Red stays for links and buttons.
- Opening a page selects the area it belongs to. A page in several menus
  keeps the area the person was in, also after a reload. Pages in no menu
  (search results, Recycle Bin) keep the area, but not Home.

| Tile | Menu |
| --- | --- |
| Sales | Leads, Contacts, Accounts, Opportunities, Quotes, Campaigns, Products, Price Books, Forecasts, Analytics; Objects: the custom objects |
| Service | Contacts, Accounts, until Cases exist |
| Marketing | Campaigns, Contacts, Leads, List emails, Analytics |
| Settings | Commerce: Products, Price Books; Automation: Flows, Workflow rules, Assignment rules; Setup |

Entries the person can't open stay out, as before. Automation and Setup need
access to Setup. A tile whose menu is empty says so.

## Search

- A drop-down attached to the start of the search box, "All" by default. It
  lists the types the person can search.
- It limits the suggestions, the recently viewed records and the results
  page, whose address holds it (`type`). A type the person can't search
  counts as All.
- Changing it on the results page searches again.
- The server needs no change: `parameterizedSearch` already takes `sobject`.

## Approaches

One was sensible: change the existing sidebar and search components. A
separate navigation library or new server endpoints would add weight without
a gain. Considered for Service: leave the tile out, or show it with a note
that it comes later. The maintainer chose Contacts and Accounts.

## Left to the builder

Tile sizes, the exact shades (checked for contrast) and the file layout.
