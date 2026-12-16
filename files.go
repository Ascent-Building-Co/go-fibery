package fibery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"
)

const filesPath = "/api/files"

// File is a file Fibery holds: what an upload answers with, and what a
// Files field's items are. Secret is the key its content is downloaded by,
// so it is kept as a password is. Checksum is the SHA-256 of the content,
// in hex.
type File struct {
	ID            string `json:"fibery/id"`
	Name          string `json:"fibery/name"`
	ContentType   string `json:"fibery/content-type"`
	Secret        string `json:"fibery/secret"`
	ContentLength int64  `json:"fibery/content-length"`
	Checksum      string `json:"fibery/checksum"`
}

// UploadFile uploads content as a file called name, of contentType
// ("" leaves the type to Fibery), and returns the file made. The content
// is streamed, not held, so the request is made once: a failure is not
// tried again. The file is on no entity until it is added to a Files field
// (fibery.entity/add-collection-items, by its ID).
func (c *Client) UploadFile(ctx context.Context, name, contentType string, content io.Reader) (File, error) {
	if name == "" {
		return File{}, errors.New("fibery: a file to upload needs a name")
	}
	if err := c.pace(ctx); err != nil {
		return File{}, err
	}
	auth, err := c.authorization()
	if err != nil {
		return File{}, err
	}
	pr, pw := io.Pipe()
	form := multipart.NewWriter(pw)
	go func() {
		head := textproto.MIMEHeader{}
		head.Set("Content-Disposition", mimeDisposition(name))
		if contentType != "" {
			head.Set("Content-Type", contentType)
		}
		part, err := form.CreatePart(head)
		if err == nil {
			_, err = io.Copy(part, content)
		}
		if err == nil {
			err = form.Close()
		}
		pw.CloseWithError(err)
	}()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+filesPath, pr)
	if err != nil {
		pr.Close()
		return File{}, fmt.Errorf("fibery: build request: %w", err)
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Content-Type", form.FormDataContentType())
	resp, err := c.hc.Do(req)
	if err != nil {
		pr.Close()
		return File{}, fmt.Errorf("fibery: upload a file: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return File{}, fmt.Errorf("fibery: upload a file: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return File{}, &APIError{Status: resp.StatusCode, Method: http.MethodPost, Path: filesPath, Body: string(body)}
	}
	var f File
	if err := json.Unmarshal(body, &f); err != nil || f.ID == "" {
		return File{}, errors.New("fibery: upload a file: the answer names no file")
	}
	return f, nil
}

// mimeDisposition is the form-data header of the "file" part called name.
func mimeDisposition(name string) string {
	quote := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\r", " ", "\n", " ")
	return `form-data; name="file"; filename="` + quote.Replace(name) + `"`
}

// UploadFileFromURL has Fibery fetch the file at address itself and keep
// it as name ("" leaves the name to Fibery). The address is often a key
// to the content (a signed link), so an error never says it, nor what
// Fibery answered about it.
func (c *Client) UploadFileFromURL(ctx context.Context, address, name string) (File, error) {
	body := map[string]string{"url": address}
	if name != "" {
		body["name"] = name
	}
	var f File
	err := c.do(ctx, http.MethodPost, filesPath+"/from-url", body, &f)
	var api *APIError
	switch {
	case errors.As(err, &api):
		return File{}, &APIError{Status: api.Status, Method: api.Method, Path: api.Path, Body: "(not shown: it may say the address)"}
	case err != nil:
		return File{}, err
	case f.ID == "":
		return File{}, errors.New("fibery: upload a file from a URL: the answer names no file")
	}
	return f, nil
}

// DownloadFile opens the content of the file with the secret (a File's
// Secret, or "fibery/secret" selected from a Files field). The caller
// closes it. The secret is never in an error.
func (c *Client) DownloadFile(ctx context.Context, secret string) (io.ReadCloser, error) {
	const shown = filesPath + "/<secret>"
	if secret == "" || strings.ContainsAny(secret, "/?#%\\") || strings.Contains(secret, "..") {
		return nil, errors.New("fibery: download a file: that is no file's secret")
	}
	if err := c.pace(ctx); err != nil {
		return nil, err
	}
	auth, err := c.authorization()
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+filesPath+"/"+url.PathEscape(secret), nil)
	if err != nil {
		return nil, errors.New("fibery: download a file: the request could not be built")
	}
	req.Header.Set("Authorization", auth)
	resp, err := c.hc.Do(req)
	if err != nil {
		// A transport error says the address, and the address the secret.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, fmt.Errorf("fibery: GET %s: %w", shown, err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, &APIError{Status: resp.StatusCode, Method: http.MethodGet, Path: shown, Body: "(not shown)"}
	}
	return resp.Body, nil
}
