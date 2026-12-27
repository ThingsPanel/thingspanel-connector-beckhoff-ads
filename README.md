# Beckhoff ADS read-only ThingsPanel connector (candidate)

Poll configured AMS/ADS memory locations via TCP 48898, ADS Read command 2. This is raw index-group and index-offset scalar mode, not symbol-handle discovery, subscriptions, sum commands, write, routing configuration or Secure ADS. Configure a PLC-approved route for the sender AMS Net ID and AMS port before use.

```json
{"source_id":"line02","host":"192.0.2.10","target_net_id":"192.0.2.10.1.1","source_net_id":"192.0.2.20.1.1","target_ams_port":851,"source_ams_port":32905,"points":[{"name":"counter","index_group":"0x4020","index_offset":"100","type":"DINT"}]}
```

Example offset is illustrative: obtain actual group, offset and type from authorized PLC owner. Explicitly configure endian-compatible scalar type. Each configured source returns one bindable device, with field names mapped to typed telemetry and collection-time observed_at. Reject mismatched addresses, invoke ID, lengths and ADS errors; no partial readings published. No remote route changes performed. Standard network segmentation required.

Sources: [AMS/TCP packet](https://infosys.beckhoff.com/content/1033/tcadscommon/12440280843.html), [AMS header](https://infosys.beckhoff.com/content/1033/tc3_grundlagen/115847307.html), [ADS read reference](https://infosys.beckhoff.com/content/1033/tcplclibsystem/11827814795.html).

`go test ./...` exercises independent TCP fixture with split reply, typed value and mismatched invoke; `go build .`. Deployment metadata is example-only; sign valid package and perform platform real-device acceptance before release. Apache-2.0 connector; no live TwinCAT hardware nor platform installation tested.
