// Builds every Lambda in functions/ for Linux, into .build/<name>.zip with one executable file called
// "bootstrap" in it: what AWS's provided.al2023 runtime (and MiniStack) runs. serverless.yml deploys
// these zips. From the project root:
//
//	go run ./scripts/build
//
// The binaries are for your computer's architecture (amd64, or arm64 on a Mac with an M chip): MiniStack
// runs them in its own container, which Docker runs with that same architecture. GOARCH=... overrides it.
package main

import (
	"archive/zip"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

const out = ".build"

// Extra files that go into one Lambda's zip next to bootstrap: the proxy's certificate (OCM_CA_FILE,
// README "Mreža sa proxy-jem"). Only if the folder exists: usually it doesn't.
var extra = map[string]string{"sync-chargers": "certs"}

func main() {
	if err := build(); err != nil {
		fmt.Fprintln(os.Stderr, "build:", err)
		os.Exit(1)
	}
}

func build() error {
	arch := os.Getenv("GOARCH")
	if arch == "" {
		arch = runtime.GOARCH
	}
	if err := os.RemoveAll(out); err != nil {
		return err
	}
	functions, err := os.ReadDir("functions")
	if err != nil {
		return fmt.Errorf("run it from the project root: %w", err)
	}
	for _, function := range functions {
		if !function.IsDir() {
			continue
		}
		name := function.Name()
		binary := filepath.Join(out, name, "bootstrap")
		// CGO_ENABLED=0: one static binary, without the C library, so it runs in any Linux container.
		// lambda.norpc: without the old go1.x runtime's RPC code, which provided.al2023 doesn't use.
		// -s -w: without debug symbols, a smaller zip.
		cmd := exec.Command("go", "build", "-tags", "lambda.norpc", "-trimpath", "-ldflags", "-s -w",
			"-o", binary, "./functions/"+name)
		cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH="+arch, "CGO_ENABLED=0")
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("go build ./functions/%s: %w", name, err)
		}
		archive := filepath.Join(out, name+".zip")
		if err := zipFiles(archive, binary, extra[name]); err != nil {
			return err
		}
		info, _ := os.Stat(archive)
		fmt.Printf("%-28s %5.1f MB  (linux/%s)\n", archive, float64(info.Size())/1e6, arch)
	}
	return nil
}

// zipFiles writes the zip: bootstrap (executable), and the files in extraDir under the same path.
func zipFiles(archive, binary, extraDir string) error {
	file, err := os.Create(archive)
	if err != nil {
		return err
	}
	defer file.Close()
	writer := zip.NewWriter(file)
	if err := add(writer, binary, "bootstrap", 0o755); err != nil {
		return err
	}
	if extraDir != "" {
		err := filepath.WalkDir(extraDir, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			return add(writer, path, filepath.ToSlash(path), 0o644)
		})
		if err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return writer.Close()
}

func add(writer *zip.Writer, path, name string, mode fs.FileMode) error {
	header := &zip.FileHeader{Name: name, Method: zip.Deflate}
	// The file's mode (rwxr-xr-x) is kept in the zip: Lambda can't run a bootstrap that isn't executable.
	header.SetMode(mode)
	target, err := writer.CreateHeader(header)
	if err != nil {
		return err
	}
	source, err := os.Open(path)
	if err != nil {
		return err
	}
	defer source.Close()
	_, err = io.Copy(target, source)
	return err
}
