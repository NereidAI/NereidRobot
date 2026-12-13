<!-- Copyright (C) 2026 NereidAI; SPDX-License-Identifier: Apache-2.0 -->

# L1: in-process connector demo

`demoline` is a complete `robot.Connector` implementation for a trivial
line protocol (`<Resource>=<value>\n`). It is the structural template for the
Lite3 UDP connector (WP-12): same interface, same factory registration, same
single-device lifetime, but with transport streams injected so the demo
needs no sockets.

## Contract surface

Every new transport implements exactly these methods from
`internal/robot/connector.go`:

- `Kind() string`
- `Connect(ctx) error`
- `Read(ctx, resource) (robot.Reading, error)`
- `Write(ctx, robot.Command) error`
- `Close() error` (idempotent, safe before Connect)

Action-capable transports additionally implement the optional
`robot.ActionConnector` interface; the driver detects it by type assertion.

## Registering the kind

One line next to the existing mock and zenoh registrations in
`internal/driver/driver.go`:

```
registry.Register(demoline.Kind, demoline.NewFactory(reader, writer))
```

A real connector builds its socket inside `Connect` from protocol properties
(for example an `Endpoint` key) instead of receiving streams.

## Verify offline

```
go test ./examples/l1-connector/...
```

The tests cover frame decoding, cached reads, outbound writes, idempotent
close, and the registry registration/duplicate-rejection behavior. Nothing
opens a network socket.
