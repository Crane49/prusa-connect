# The Prusa interfaces as definition files

`domain-common.md` and `domain-3d-print.md` of the Fractal specification
define the interfaces of a Prusa printer. The JSON files in this folder
describe the same interfaces in the format that `sdk/fractal/schema` loads.
The repository has one copy of them. Go code reads them through the embedded
filesystem `prusa.Files`. The tests of `sdk/fractal/schema` load them and
compare them with the specification. The Fractal module loads them to build
the interfaces it serves.

## The version of the specification

The files follow the specification as the Fractal team published it on
2026-10-20.

`TestPrusaFilesMatchTheSpecification` in `sdk/fractal/schema` reads both
documents from the folder that `FRACTAL_SPECS_DIR` names on a developer
machine. It fails when an exposure, a property, method, parameter, type,
access mode, nullable flag or enumeration value differs. The test skips when
the variable is not set, so CI does not need the specification.

## The enumerations are in one file

`enums.json` defines every enumeration. `FDMPrinterHead1` and `FilamentSlot1`
both use `FDMMaterial`, so a new filament material is one added line in
`enums.json`. With a copy of the enumeration in each interface file, a new
material would be a line in each file, and the copies could differ.

## The interfaces of a printer on a server below

`DeviceName1`, `Presence1`, `RemoteControl1`, `PrintHistory1`, `PrintFile1`,
`PrintOutcome1` and `PrinterStorage1` are not in the
specification of 2026-10-20. A server that holds a printer publishes them on
the printer's node. A server above then shows that printer as one of its own
devices. [ADR-20261219-3jt](../../../docs/decisions/20261219-3jt-fractal-shows-the-printers-of-the-servers-below-as-devices.md) rule 12
lists their members. `HistoryOutcome` in `enums.json` is how a print in
`PrintHistory1` ended.

Until the specification defines them, `TestPrusaFilesMatchTheSpecification`
passes only against a copy of the specification that carries them.

## The page of PrintHistory1.List

`PrintHistory1.List(after)` returns one page of the prints that have ended,
newest first, as JSON text. The `description` of the method in
`PrintHistory1.json` says the same in short. `after` is empty for the first
page, and the `next` of the page before for every later one. `next` is null on
the last page. A page carries at most 100 prints.

```json
{
  "jobs": [
    {
      "id": "0193f0a2-…",
      "jobNumber": "417",
      "path": "/usb/box.bgcode",
      "displayName": "box.bgcode",
      "size": 1048576,
      "state": "BLOCKED",
      "progress": 100,
      "started": 1766130000000,
      "ended": 1766133600000,
      "outcome": "FINISHED"
    }
  ],
  "next": "…"
}
```

`id` names the print on the server that holds the printer and stays the same
at every call. `started` and `ended` are Unix milliseconds. `state` is a value
of `PrinterState`, the `Printer1.state` of the printer when the print ended.
`outcome` is a value of `HistoryOutcome`: `FINISHED`, `FAILED` or `CANCELLED`.
Every member but `id` and `ended` may be null when it is not known.
`prusa.HistoryPage` encodes and reads the text, and refuses a state or an
outcome its enumeration does not list.

## PrinterStorage1 is not ContentStore1

`PrinterStorage1` is one storage of a printer, such as its USB drive. Its
instance id is the name of the storage. `List(identity)` returns a listing in
the format of `sdk/fractal/files`, as `ContentStore1.List` does, and
`rootHash` names the listing of the root folder.

The two differ in what the identity of a file names. In `ContentStore1` it is
the digest of the bytes of the file, and a server above fetches the file by
it. A printer gives no digest of its files. In `PrinterStorage1` the identity
of a file is the SHA-256 of the storage name, the path, the size and the time
of change. No server serves the file by it. Every server reads `ContentStore1`
as a shared folder, so a storage of a printer has an interface of its own. A
printer reports no capacity, so the interface has no `capacity`.
