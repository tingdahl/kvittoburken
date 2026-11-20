// readpb is a debug tool for inspecting binary protobuf (.pb / .pb.br) files
// produced by the bokforing application.
//
// Usage (run from the repo root):
//
//	go run scripts/readpb.go <path/to/file.pb[.br]>
//
// The tool:
//  1. Detects the document type and major version from the filename
//     (e.g. "accounting.v1.pb.br" → accounting, v1).
//  2. Optionally decompresses Zstandard (.pb.zst / .pb.br) using klauspost/compress/zstd.
//  3. Peeks at the raw wire encoding to extract schema_minor_version (field 1)
//     and last_modified_by_commit (field 2) without needing a schema yet.
//  4. Searches git history for the .proto file at the exact commit stored in
//     the document, falling back to the current HEAD version.
//  5. Compiles the .proto via protoc to a FileDescriptorSet, then uses
//     dynamicpb + protojson to decode and pretty-print the full message as JSON.
//
//go:build ignore

package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/klauspost/compress/zstd"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"
)

// domainInfo maps a filename stem to the proto file path and top-level message.
type domainInfo struct {
	// protoPath is the versioned proto path relative to the repo root.
	protoPath string
	// fallbackProtoPath is the old unversioned name to try in older commits.
	fallbackProtoPath string
	// topMessage is the fully-qualified top-level message name (e.g. "accounting.AccountingProto").
	topMessage string
}

// domainMap maps filename stems (with or without .vN suffix) to their domain info.
// Filename stems are the base name with .pb and .br stripped.
var domainMap = map[string]domainInfo{
	"accounting.v1": {
		protoPath:         "server/accounting/accounting.v1.proto",
		fallbackProtoPath: "server/accounting/accounting.proto",
		topMessage:        "accounting.AccountingProto",
	},
	"banking.v1": {
		protoPath:         "server/banking/banking.v1.proto",
		fallbackProtoPath: "server/banking/banking.proto",
		topMessage:        "banking.BankingProto",
	},
	"files.v1": {
		protoPath:         "server/files/files.v1.proto",
		fallbackProtoPath: "server/files/files.proto",
		topMessage:        "files.FilesCatalogProto",
	},
	"users.v1": {
		protoPath:         "server/users/users.v1.proto",
		fallbackProtoPath: "server/users/users.proto",
		topMessage:        "users.UsersProto",
	},
	"company.v1": {
		protoPath:         "server/companies/companies.v1.proto",
		fallbackProtoPath: "server/companies/companies.proto",
		topMessage:        "companies.CompanyProtoRow",
	},
	// Legacy names without version suffix
	"accounting": {
		protoPath:         "server/accounting/accounting.v1.proto",
		fallbackProtoPath: "server/accounting/accounting.proto",
		topMessage:        "accounting.AccountingProto",
	},
	"banking": {
		protoPath:         "server/banking/banking.v1.proto",
		fallbackProtoPath: "server/banking/banking.proto",
		topMessage:        "banking.BankingProto",
	},
	"files": {
		protoPath:         "server/files/files.v1.proto",
		fallbackProtoPath: "server/files/files.proto",
		topMessage:        "files.FilesCatalogProto",
	},
	"users": {
		protoPath:         "server/users/users.v1.proto",
		fallbackProtoPath: "server/users/users.proto",
		topMessage:        "users.UsersProto",
	},
	"company": {
		protoPath:         "server/companies/companies.v1.proto",
		fallbackProtoPath: "server/companies/companies.proto",
		topMessage:        "companies.CompanyProtoRow",
	},
}

func main() {
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: go run scripts/readpb.go <file.pb[.br]>\n\n")
		fmt.Fprintf(os.Stderr, "Decodes a bokforing protobuf document and prints it as JSON.\n\n")
		fmt.Fprintf(os.Stderr, "Supported file types:\n")
		for k, v := range domainMap {
			fmt.Fprintf(os.Stderr, "  %-20s → %s\n", k+".pb[.br]", v.topMessage)
		}
		fmt.Fprintln(os.Stderr)
	}
	flag.Parse()

	if flag.NArg() < 1 {
		flag.Usage()
		os.Exit(1)
	}

	pbFile := flag.Arg(0)

	// 1. Identify domain from filename.
	domain, info, err := identifyDomain(pbFile)
	if err != nil {
		log.Fatalf("Cannot identify domain from filename %q: %v\n\n"+
			"Expected filename to contain one of: accounting, banking, files, users, company", filepath.Base(pbFile), err)
	}
	log.Printf("Domain: %s → top-level message: %s", domain, info.topMessage)

	// 2. Read the file.
	raw, err := os.ReadFile(pbFile)
	if err != nil {
		log.Fatalf("Failed to read %q: %v", pbFile, err)
	}

	// 3. Decompress if zstd (.pb.zst or legacy .pb.br object key).
	pbData := raw
	if strings.HasSuffix(pbFile, ".zst") || strings.HasSuffix(pbFile, ".br") {
		log.Printf("Decompressing zstd payload...")
		decoder, decErr := zstd.NewReader(nil)
		if decErr != nil {
			log.Fatalf("Failed to initialize zstd decoder: %v", decErr)
		}
		defer decoder.Close()
		pbData, err = decoder.DecodeAll(raw, nil)
		if err != nil {
			log.Fatalf("Zstd decompression failed: %v\n\nIf the file was downloaded directly from the object store without "+
				"the server decompressing it, make sure you're reading the raw compressed bytes.", err)
		}
	}

	// 4. Peek at the raw wire to extract the version header without a schema.
	schemaMinor, commitHash := peekVersionHeader(pbData)
	log.Printf("schema_minor_version: %d", schemaMinor)
	if commitHash != "" {
		log.Printf("last_modified_by_commit: %s", commitHash)
	} else {
		log.Printf("last_modified_by_commit: (not present or empty — may be a legacy document)")
	}

	// 5. Find repo root (so we can call git).
	repoRoot, err := gitRepoRoot()
	if err != nil {
		log.Fatalf("Cannot determine git repo root: %v", err)
	}

	// 6. Get the .proto content from git at the commit embedded in the document.
	protoContent, resolvedRef, err := getProtoFromGit(repoRoot, info, commitHash)
	if err != nil {
		log.Fatalf("Failed to retrieve .proto: %v", err)
	}
	log.Printf("Proto source: %s", resolvedRef)

	// 7. Compile the .proto to a FileDescriptorSet via protoc.
	fds, err := compileProto(protoContent, info.protoPath)
	if err != nil {
		log.Fatalf("Failed to compile proto: %v", err)
	}

	// 8. Build a protoreflect.MessageDescriptor for the top-level message.
	msgDesc, err := findMessageDescriptor(fds, info.topMessage)
	if err != nil {
		log.Fatalf("Failed to find message %q: %v", info.topMessage, err)
	}

	// 9. Decode the binary protobuf using a dynamic message.
	dynMsg := dynamicpb.NewMessage(msgDesc)
	if err := proto.Unmarshal(pbData, dynMsg); err != nil {
		log.Fatalf("Failed to unmarshal proto: %v\n\nThis may indicate the file is corrupted or the wrong message type was inferred.", err)
	}

	// 10. Pretty-print as JSON.
	marshaller := protojson.MarshalOptions{
		Multiline:       true,
		Indent:          "  ",
		EmitUnpopulated: false,
		UseProtoNames:   true,
	}
	jsonBytes, err := marshaller.Marshal(dynMsg)
	if err != nil {
		log.Fatalf("Failed to marshal to JSON: %v", err)
	}

	fmt.Fprintf(os.Stderr, "\n=== %s (schema_minor=%d, commit=%s) ===\n\n",
		info.topMessage, schemaMinor, shortHash(commitHash))
	fmt.Println(string(jsonBytes))
}

// identifyDomain parses the filename to find the matching domain key.
func identifyDomain(path string) (string, domainInfo, error) {
	base := filepath.Base(path)
	// Strip extensions: .br and .pb
	base = strings.TrimSuffix(base, ".br")
	base = strings.TrimSuffix(base, ".pb")
	// base is now e.g. "accounting.v1" or "accounting"

	if info, ok := domainMap[base]; ok {
		return base, info, nil
	}

	// Try prefix/substring match for paths like "companies/123/accounting.v1.pb.br"
	for key, info := range domainMap {
		if strings.Contains(base, key) {
			return key, info, nil
		}
	}

	return "", domainInfo{}, fmt.Errorf("no known domain matched %q", base)
}

// peekVersionHeader reads the first two proto3 wire fields without a schema:
//   - Field 1 (varint): schema_minor_version
//   - Field 2 (bytes):  last_modified_by_commit
//
// Both fields are present in all top-level docstore messages by convention.
func peekVersionHeader(data []byte) (schemaMinor int32, commit string) {
	b := data
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]

		switch {
		case num == 1 && typ == protowire.VarintType:
			v, n2 := protowire.ConsumeVarint(b)
			if n2 < 0 {
				return
			}
			schemaMinor = int32(v)
			b = b[n2:]

		case num == 2 && typ == protowire.BytesType:
			v, n2 := protowire.ConsumeBytes(b)
			if n2 < 0 {
				return
			}
			commit = string(v)
			b = b[n2:]
			return // We have what we need

		default:
			n2 := protowire.ConsumeFieldValue(num, typ, b)
			if n2 < 0 {
				return
			}
			b = b[n2:]
		}
	}
	return
}

// gitRepoRoot returns the root directory of the current git repository.
func gitRepoRoot() (string, error) {
	out, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return "", fmt.Errorf("git rev-parse --show-toplevel: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

// getProtoFromGit fetches the .proto file content from git.
// Priority order:
//  1. commitHash:protoPath  (versioned name at the exact commit)
//  2. commitHash:fallbackProtoPath  (unversioned name at that commit)
//  3. HEAD:protoPath  (current version)
//  4. HEAD:fallbackProtoPath  (current unversioned)
//  5. Working-tree filesystem fallback
func getProtoFromGit(repoRoot string, info domainInfo, commitHash string) ([]byte, string, error) {
	type attempt struct {
		commit string
		path   string
	}

	var attempts []attempt
	if commitHash != "" {
		attempts = append(attempts,
			attempt{commitHash, info.protoPath},
			attempt{commitHash, info.fallbackProtoPath},
		)
	}
	attempts = append(attempts,
		attempt{"HEAD", info.protoPath},
		attempt{"HEAD", info.fallbackProtoPath},
	)

	for _, a := range attempts {
		ref := a.commit + ":" + a.path
		out, err := exec.Command("git", "-C", repoRoot, "show", ref).Output()
		if err == nil && len(out) > 0 {
			label := fmt.Sprintf("git %s:%s", a.commit, a.path)
			return out, label, nil
		}
	}

	// Filesystem fallback
	for _, p := range []string{info.protoPath, info.fallbackProtoPath} {
		full := filepath.Join(repoRoot, p)
		content, err := os.ReadFile(full)
		if err == nil {
			return content, "filesystem:" + p, nil
		}
	}

	return nil, "", fmt.Errorf(
		"proto file not found for domain (tried %s and %s) at commit %q and HEAD",
		info.protoPath, info.fallbackProtoPath, commitHash,
	)
}

// compileProto writes the proto content to a temp directory and invokes
// protoc to produce a binary FileDescriptorSet.
func compileProto(protoContent []byte, logicalPath string) (*descriptorpb.FileDescriptorSet, error) {
	tmpDir, err := os.MkdirTemp("", "readpb-*")
	if err != nil {
		return nil, fmt.Errorf("mktemp: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	// Write the proto file preserving the package subdirectory structure so
	// that the package declaration matches the include path.
	// logicalPath: "server/accounting/accounting.v1.proto"
	// → written to: <tmp>/server/accounting/accounting.v1.proto
	protoFilePath := filepath.Join(tmpDir, logicalPath)
	if err := os.MkdirAll(filepath.Dir(protoFilePath), 0755); err != nil {
		return nil, fmt.Errorf("mkdir %s: %w", filepath.Dir(protoFilePath), err)
	}
	if err := os.WriteFile(protoFilePath, protoContent, 0644); err != nil {
		return nil, fmt.Errorf("write proto: %w", err)
	}

	descFile := filepath.Join(tmpDir, "descriptor.pb")

	// Build -I include paths:
	//   <tmp>  — root so "server/accounting/..." resolves
	//   <tmp>/server  — so "accounting/..." resolves
	//   <tmp>/server/accounting  — so "accounting.v1.proto" resolves directly
	pkgDir := filepath.Dir(protoFilePath)
	serverDir := filepath.Dir(pkgDir)

	cmd := exec.Command(
		"protoc",
		"--descriptor_set_out="+descFile,
		"--include_imports",
		"-I", tmpDir,
		"-I", serverDir,
		"-I", pkgDir,
		protoFilePath,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("protoc: %w\n%s", err, string(out))
	}

	descData, err := os.ReadFile(descFile)
	if err != nil {
		return nil, fmt.Errorf("read descriptor: %w", err)
	}

	fds := &descriptorpb.FileDescriptorSet{}
	if err := proto.Unmarshal(descData, fds); err != nil {
		return nil, fmt.Errorf("parse FileDescriptorSet: %w", err)
	}
	return fds, nil
}

// findMessageDescriptor builds a protoreflect.MessageDescriptor for the named
// message from a compiled FileDescriptorSet.
// fullName format: "<package>.<MessageName>" e.g. "accounting.AccountingProto"
func findMessageDescriptor(fds *descriptorpb.FileDescriptorSet, fullName string) (protoreflect.MessageDescriptor, error) {
	// Split "accounting.AccountingProto" → pkg="accounting", msg="AccountingProto"
	parts := strings.SplitN(fullName, ".", 2)
	if len(parts) != 2 {
		return nil, fmt.Errorf("invalid full message name %q, want <package>.<Message>", fullName)
	}
	wantPkg := parts[0]
	wantMsg := parts[1]

	// Find the target FileDescriptorProto.
	var targetFDP *descriptorpb.FileDescriptorProto
	for _, f := range fds.GetFile() {
		if f.GetPackage() == wantPkg {
			for _, msg := range f.GetMessageType() {
				if msg.GetName() == wantMsg {
					targetFDP = f
					break
				}
			}
		}
		if targetFDP != nil {
			break
		}
	}
	if targetFDP == nil {
		return nil, fmt.Errorf("message %q not found in descriptor set (package=%q)", wantMsg, wantPkg)
	}

	// Build a FileDescriptor using protodesc.
	// We need to register all files in the FDS so imports resolve correctly.
	files, err := protodesc.NewFiles(fds)
	if err != nil {
		return nil, fmt.Errorf("protodesc.NewFiles: %w", err)
	}

	// Look up the message by its fully-qualified name.
	desc, err := files.FindDescriptorByName(protoreflect.FullName(fullName))
	if err != nil {
		return nil, fmt.Errorf("FindDescriptorByName(%q): %w", fullName, err)
	}

	msgDesc, ok := desc.(protoreflect.MessageDescriptor)
	if !ok {
		return nil, fmt.Errorf("descriptor %q is not a MessageDescriptor (got %T)", fullName, desc)
	}
	return msgDesc, nil
}

// shortHash returns the first 8 chars of a commit hash, or "(none)" if empty.
func shortHash(h string) string {
	if h == "" {
		return "(none)"
	}
	if len(h) > 8 {
		return h[:8]
	}
	return h
}
