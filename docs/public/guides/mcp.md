# Use SDL tools from an MCP client

Connect an approved Model Context Protocol (MCP) client to the local SDL authoring server.
A successful validation reports on the document; it creates no infrastructure.

## Before you start

Use Go 1.27.5 and a checkout of [OpenRAE/sdl](https://github.com/OpenRAE/sdl).
Use a client that supports MCP over standard input and standard output.
Approve that client's access to scenario data before sending content to it.
The server does not supply a client or a hosted service.

## Build and connect

From the repository root, build the server:

```console
go -C implementations/go build -mod=readonly -o ../../.cache/raes-mcp ./cmd/raes-mcp
```

Exit `0` creates `.cache/raes-mcp`.
Configure the client to launch that executable by its absolute path, with no arguments.
The client starts the process, initializes the MCP session, and requests the tool list.
The server waits for protocol messages on standard input.
Each message is one line of at most 1,000,000 bytes.
Standard output carries only protocol messages; logs go to standard error.

Choose `sdl_overview` to read the authoring overview.
Then call `sdl_validate` with the `sdl_content` string from your scenario.
For the [first scenario](../_static/examples/first-scenario.sdl.yaml), the result reports successful validation.
Use `sdl_diagnostics` for structured diagnostics and locations after a rejection.
Read the returned tool schema for required arguments before another call.

The client closes its session and input stream when finished.
A normal session exits `0`; an unexpected server failure exits `1`.

## Keep the result in scope

The server supplies authoring tools, not runtime execution authority.
Do not send credentials or private scenarios to an unapproved client or model service.
A validation result proves no backend effect, participant observation, or scientific outcome.
Read the [MCP reference](../api/mcp.md) and [command-line guide](cli.md) for the next task.
