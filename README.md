# LibSQL Goose Store [![Go Reference](https://pkg.go.dev/badge/github.com/crhntr/libsqlgoose.svg)](https://pkg.go.dev/github.com/crhntr/libsqlgoose) ![Go Workflow](https://github.com/crhntr/libsqlgoose/actions/workflows/go.yml/badge.svg)

Store is an alternate Goose Store implementation that parses INTEGER timestamp value using time.Unix
instead of passing a time.Time to Scan. I am not sure why it was failing in my app (both mine and the Turso Driver)
now seem to work, but I decided to publish my hack here.
