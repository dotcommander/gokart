# Signed object downloads and uploads

Run the standalone example from this directory with Go 1.26 or later.

```sh
GOWORK=off go run .
GOWORK=off go test .
```

The command calls the AWS SDK v2 presigner with the dummy credentials and reserved endpoint in `demo.json`. Its JSON output describes a GET and a PUT for `recipe-bucket/reports/hello world.txt`. Both expire 900 seconds after the timestamp in their signature.

A caller needs the method, URL, and signed headers for each request. For this upload, the client derives `Host` from the URL and must send `X-Amz-Meta-Owner: recipe`. The signature allows any body and content type. In a deployed application, supply credentials through the application's credential provider and treat the signed URLs as bearer credentials.

The local tests check request construction, including key escaping, expiry, and the complete header set. Provider acceptance requires a live transfer.
