package utils

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/pkg/errors"
)

// CommandRunner owns one exact external command and does not return until all
// command-owned work has stopped.
type CommandRunner interface {
	Run(context.Context, string, []string, io.Writer) error
}

// FFmpegOptions makes merge process ownership explicit for library callers.
// Executable is used exactly as supplied; the library never searches PATH.
type FFmpegOptions struct {
	Context    context.Context
	Executable string
	Runner     CommandRunner
}

func (options FFmpegOptions) validate() error {
	if options.Context == nil {
		return errors.New("ffmpeg context is required")
	}
	if err := options.Context.Err(); err != nil {
		return err
	}
	if strings.TrimSpace(options.Executable) == "" {
		return errors.New("ffmpeg executable is required")
	}
	if options.Runner == nil {
		return errors.New("ffmpeg command runner is required")
	}
	return nil
}

func runMergeCmd(options FFmpegOptions, args []string, paths []string, mergeFilePath string) error {
	if err := options.validate(); err != nil {
		return err
	}
	var stderr bytes.Buffer
	if err := options.Runner.Run(options.Context, options.Executable, args, &stderr); err != nil {
		return errors.Errorf("%s\n%s", err, stderr.String())
	}

	if mergeFilePath != "" {
		os.Remove(mergeFilePath) // nolint
	}
	// remove parts
	for _, path := range paths {
		os.Remove(path) // nolint
	}
	return nil
}

// MergeFilesWithSameExtension merges files that have the same extension into one.
// Can also handle merging audio and video.
func MergeFilesWithSameExtension(options FFmpegOptions, paths []string, mergedFilePath string) error {
	cmds := []string{
		"-y",
	}
	for _, path := range paths {
		cmds = append(cmds, "-i", path)
	}
	cmds = append(cmds, "-c:v", "copy", "-c:a", "copy", mergedFilePath)

	return runMergeCmd(options, cmds, paths, "")
}

// MergeToMP4 merges video parts to an MP4 file.
func MergeToMP4(options FFmpegOptions, paths []string, mergedFilePath string, filename string) error {
	mergeFilePath := filename + ".txt" // merge list file should be in the current directory

	// write ffmpeg input file list
	mergeFile, err := os.Create(mergeFilePath)
	if err != nil {
		return err
	}
	for _, path := range paths {
		if _, err := mergeFile.Write([]byte(fmt.Sprintf("file '%s'\n", path))); err != nil {
			_ = mergeFile.Close()
			return err
		}
	}
	if err := mergeFile.Close(); err != nil {
		return err
	}

	args := []string{
		"-y", "-f", "concat", "-safe", "0",
		"-i", mergeFilePath, "-c", "copy", "-bsf:a", "aac_adtstoasc", mergedFilePath,
	}
	return runMergeCmd(options, args, paths, mergeFilePath)
}

// ISO 639-2 language code mapping
var langToISO = map[string]string{
	"zh": "chi", "en": "eng", "ja": "jpn", "ko": "kor",
	"es": "spa", "fr": "fre", "de": "ger", "ru": "rus",
	"pt": "por", "it": "ita", "nl": "nld", "sv": "swe",
	"no": "nor", "fi": "fin", "da": "dan", "pl": "pol",
}

// toISO639 converts language code (e.g. "en-US") to ISO 639-2 (e.g. "eng")
func toISO639(lang string) string {
	base := strings.ToLower(lang)
	if i := strings.IndexAny(base, "-_"); i != -1 {
		base = base[:i]
	}
	if iso, ok := langToISO[base]; ok {
		return iso
	}
	if len(base) == 3 {
		return base
	}
	return "und"
}

// subtitleCodec returns the appropriate subtitle codec for the container format
func subtitleCodec(ext string) string {
	switch strings.ToLower(ext) {
	case ".mp4":
		return "mov_text"
	case ".webm":
		return "webvtt"
	default:
		return ""
	}
}

// EmbedSubtitles embeds subtitles into the video.
func EmbedSubtitles(options FFmpegOptions, videoPath string, subtitlePaths []string, langs []string) error {
	ext := filepath.Ext(videoPath)
	tempOutput := videoPath + ".temp" + ext

	// Build ffmpeg command
	cmds := []string{"-y", "-i", videoPath}
	for _, subPath := range subtitlePaths {
		cmds = append(cmds, "-i", subPath)
	}

	cmds = append(cmds,
		"-map", "0", "-dn", "-ignore_unknown",
		"-c", "copy",
	)

	if codec := subtitleCodec(ext); codec != "" {
		cmds = append(cmds, "-c:s", codec)
	}

	// Exclude existing subtitles, then map new ones
	cmds = append(cmds, "-map", "-0:s")
	for i, lang := range langs {
		if i >= len(subtitlePaths) {
			break
		}
		iso := toISO639(lang)
		cmds = append(cmds,
			"-map", fmt.Sprintf("%d:0", i+1),
			fmt.Sprintf("-metadata:s:s:%d", i), fmt.Sprintf("language=%s", iso),
			fmt.Sprintf("-metadata:s:s:%d", i), fmt.Sprintf("handler_name=%s", lang),
			fmt.Sprintf("-metadata:s:s:%d", i), fmt.Sprintf("title=%s", lang),
		)
	}

	cmds = append(cmds, tempOutput)

	if err := runMergeCmd(options, cmds, []string{videoPath}, ""); err != nil {
		return err
	}
	return os.Rename(tempOutput, videoPath)
}
