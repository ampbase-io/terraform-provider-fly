package fly

import (
	"context"
	"errors"

	"github.com/ampbase-io/terraform-provider-fly/flyio"
)

// appGone reports whether readErr, from listing something under app, means the
// app itself no longer exists, so everything under it is gone too. When it
// does not, the error returned is the one to report.
//
// A 404 on the listing is not enough. Fly's ip_assignments endpoint also
// answers 404 "app not found" for a live app when the token has expired, and
// dropping the address from state on that would leak it. The app's own endpoint
// tells the two apart: it refuses such a token with a 403 and answers 404 only
// for an app that is not there.
func appGone(ctx context.Context, client *flyio.Client, app string, readErr error) (bool, error) {
	if !flyio.IsNotFound(readErr) {
		return false, readErr
	}
	switch info, err := client.GetApp(ctx, app); {
	case err != nil:
		return false, errors.Join(readErr, err)
	case info != nil:
		return false, readErr
	}
	return true, nil
}

// certGone reports whether a certificate that GetCertificate did not find is
// really gone: the app's certificates can be listed, so the 404 was about this
// one, or the app is gone too. When neither holds, the error returned is the
// one to report.
//
// The 404 alone is not enough. Fly answers an expired token with 404 "app not
// found" for the certificate of a live app, and dropping it from state on that
// plans a second one.
func certGone(ctx context.Context, client *flyio.Client, app string) (bool, error) {
	if err := client.CertificatesReadable(ctx, app); err != nil {
		return appGone(ctx, client, app, err)
	}
	return true, nil
}
