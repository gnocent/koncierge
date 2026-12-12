# Export

This page answers: how do I download a list, a curve or a map as a file?

## Lists

The **Export** button of a list (topics, groups and families; ACLs, accounts and quotas; the journal of events) writes the whole list at the filters of the screen, not only the page shown. Koncierge reads the API again page by page (500 lines at a time) and writes the file only once the last page is in.

- A page that fails stops the reading, says which and why, and writes nothing, so that a truncated export never passes for a complete one. "Resume" goes on from that page.
- The file is named `koncierge-<cluster>-<view>-<date>.csv` or `.json`; the date is that of the view.

### JSON

`{cluster, view, at, filters, items}`. `at` is the date of the view in milliseconds, `filters` what is sent to the API (empty ones left out), `items` what the API returns, as it returns it.

### CSV

Two comment lines (`# at=<ISO date>` and `# filters=<JSON>`), a line of headers, then one line per item. Lines end with CRLF and cells are quoted as in RFC 4180. Columns are the keys of the items in order of first appearance. A nested value is written as JSON in its cell. No units, no BOM.

## Consistency

- The journal is exported as the screen shows it: one line per capture and type. The events a line sums up are not in the file.
- A list of the organization read live carries the date of its first page. If the topology is collected between two pages, the list is read again from the first page, twice at most, then the export stops with no file ("The list changed during the export").
- The security lists have no date. A total that changes between two pages stops the export. A part Kafka refuses to read (no `Describe` right, no authorizer) stops it too, since an empty file would pass for "no ACL".

## Curves, map and flow

Every curve (broker, machine, group, topic, partition) has the same button with four formats.

- CSV and JSON: the series as the API serves it, points `{t, v}` (`t` in Unix seconds, `v` in the raw unit).
- SVG and PNG: the image of the curve with its title, scale, dates and thresholds, in a standalone file. The image always has a light ground, whatever the theme, since it is meant for a document.
- The map and the flow have one format, JSON: `items` is the answer of the API that the screen shows.

## Messages

Messages have an export of their own, made by the server. It follows the [masking](masking.md) rules.

## See also

- [Observability export](observability-export.md)
- [Masking](masking.md)
- [Reference: REST API](../reference/rest-api.md)
