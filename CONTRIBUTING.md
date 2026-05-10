# Contributing

Contributions are welcome when they keep the project independent and safe to publish.

Do not submit vendor binaries, firmware, proprietary tools, packet captures containing real traffic, call recordings, credentials, internal traces, or proprietary configuration dumps.

Before opening a pull request, run:

```bash
gofmt -w .
go vet ./...
go test ./...
```
