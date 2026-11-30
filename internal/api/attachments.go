package api

import (
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
)

// AttachmentBatch holds paths in delivery order and an opener for each path.
// A send opens and closes at most one input at a time.
type AttachmentBatch struct {
	Paths []string
	Open  func(string) (io.ReadCloser, error)
}

// AttachmentReadError means an input could not be opened or streamed.
type AttachmentReadError struct {
	Path string
	Err  error
}

func (e *AttachmentReadError) Error() string { return "could not read attachment" }
func (e *AttachmentReadError) Unwrap() error { return e.Err }

// NotifyUserWithAttachments sends a batch to the user's private chat.
func (c *Client) NotifyUserWithAttachments(ctx context.Context, token, userID, message, platform string, batch AttachmentBatch) (Delivery, error) {
	return c.notifyMultipart(ctx, "/cli/notify/user/"+url.PathEscape(userID), token, message, platform, batch)
}

// NotifyChatWithAttachments sends a batch to a chat.
func (c *Client) NotifyChatWithAttachments(ctx context.Context, token, chatID, message string, batch AttachmentBatch) (Delivery, error) {
	return c.notifyMultipart(ctx, "/cli/notify/chat/"+url.PathEscape(chatID), token, message, "", batch)
}

func (c *Client) notifyMultipart(ctx context.Context, path, token, message, platform string, batch AttachmentBatch) (Delivery, error) {
	reader, writer := io.Pipe()
	form := multipart.NewWriter(writer)
	contentType := form.FormDataContentType()
	done := make(chan struct{})
	var producerErr error
	go func() {
		defer close(done)
		producerErr = writeAttachments(form, message, platform, batch)
		_ = writer.CloseWithError(producerErr)
	}()
	status, body, err := c.callBody(ctx, http.MethodPost, path, token, reader, contentType)
	_ = reader.Close()
	<-done
	var inputErr *AttachmentReadError
	if status == 0 && errors.As(producerErr, &inputErr) {
		return Delivery{}, inputErr
	}
	return notifyResult(status, body, err)
}

func writeAttachments(form *multipart.Writer, message, platform string, batch AttachmentBatch) error {
	if err := form.WriteField("message", message); err != nil {
		return err
	}
	if platform != "" {
		if err := form.WriteField("platform", platform); err != nil {
			return err
		}
	}
	var buffer [32 * 1024]byte
	for _, path := range batch.Paths {
		// percent-encode line breaks so a basename cannot add headers to its part.
		name := strings.ReplaceAll(strings.ReplaceAll(filepath.Base(path), "\r", "%0D"), "\n", "%0A")
		part, err := form.CreateFormFile("attachments", name)
		if err != nil {
			return err
		}
		file, err := batch.Open(path)
		if err != nil {
			return &AttachmentReadError{Path: path, Err: err}
		}
		_, err = io.CopyBuffer(part, struct{ io.Reader }{file}, buffer[:])
		_ = file.Close()
		if err != nil {
			if errors.Is(err, io.ErrClosedPipe) {
				return err
			}
			return &AttachmentReadError{Path: path, Err: err}
		}
	}
	return form.Close()
}
