package slack

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
)

// CheckUploads rejects paths Slack cannot accept, so a bad path fails before
// anything is sent.
func CheckUploads(paths []string) error {
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			return fmt.Errorf("file to upload: %w", err)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("cannot upload %s: not a regular file", path)
		}
		if info.Size() == 0 {
			return fmt.Errorf("cannot upload %s: file is empty", path)
		}
	}
	return nil
}

// UploadFiles shares local files as one message, with text as its body.
// Nothing is visible in Slack until every file has uploaded.
func (c *Client) UploadFiles(ctx context.Context, channel, text, threadTS string, paths []string) ([]File, error) {
	type uploaded struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	}
	var files []uploaded
	for _, path := range paths {
		id, err := c.uploadFile(ctx, path)
		if err != nil {
			return nil, fmt.Errorf("upload %s: %w", path, err)
		}
		files = append(files, uploaded{ID: id, Title: filepath.Base(path)})
	}

	encoded, err := json.Marshal(files)
	if err != nil {
		return nil, fmt.Errorf("encode files: %w", err)
	}
	params := url.Values{"files": {string(encoded)}, "channel_id": {channel}}
	if text != "" {
		params.Set("initial_comment", text)
	}
	if threadTS != "" {
		params.Set("thread_ts", threadTS)
	}
	body, err := c.call(ctx, "files.completeUploadExternal", params)
	if err != nil {
		return nil, err
	}

	var resp struct {
		Files []File `json:"files"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("parse upload response: %w", err)
	}
	return resp.Files, nil
}

func (c *Client) uploadFile(ctx context.Context, path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}

	body, err := c.call(ctx, "files.getUploadURLExternal", url.Values{
		"filename": {filepath.Base(path)},
		"length":   {strconv.FormatInt(info.Size(), 10)},
	})
	if err != nil {
		return "", err
	}
	var target struct {
		UploadURL string `json:"upload_url"`
		FileID    string `json:"file_id"`
	}
	if err := json.Unmarshal(body, &target); err != nil {
		return "", fmt.Errorf("parse upload URL: %w", err)
	}

	// The length is fixed above, so a log still being written is cut there.
	req, err := http.NewRequestWithContext(ctx, "POST", target.UploadURL, io.LimitReader(f, info.Size()))
	if err != nil {
		return "", fmt.Errorf("create request: %w", err)
	}
	req.ContentLength = info.Size()
	req.Header.Set("Content-Type", "application/octet-stream")

	resp, err := c.transferClient().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return target.FileID, nil
}
