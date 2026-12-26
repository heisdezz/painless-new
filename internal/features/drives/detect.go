package drives

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/shirou/gopsutil/v4/disk"
	"painless-new/internal/domain"
)

var ignoredFSTypes = map[string]struct{}{
	"tmpfs":       {},
	"devtmpfs":    {},
	"squashfs":    {},
	"overlay":     {},
	"sysfs":       {},
	"proc":        {},
	"cgroup":      {},
	"cgroup2":     {},
	"rpc_pipefs":  {},
	"securityfs":  {},
	"debugfs":     {},
	"tracefs":     {},
	"pstore":      {},
	"autofs":      {},
	"mqueue":      {},
	"hugetlbfs":   {},
	"fusectl":     {},
	"configfs":    {},
	"binfmt_misc": {},
	"efivarfs":    {},
	"devpts":      {},
}

func detectSystemDrives(ctx context.Context) ([]domain.DriveInfo, error) {
	partitions, err := disk.PartitionsWithContext(ctx, false)
	if err != nil {
		return nil, err
	}

	var result []domain.DriveInfo
	seen := make(map[string]struct{}, len(partitions))

	for _, part := range partitions {
		fstype := strings.ToLower(part.Fstype)
		if _, ignored := ignoredFSTypes[fstype]; ignored {
			continue
		}

		cleanMount := filepath.Clean(part.Mountpoint)
		if cleanMount == "" || domain.IsSystemBootPath(cleanMount) {
			continue
		}
		if _, dup := seen[cleanMount]; dup {
			continue
		}
		seen[cleanMount] = struct{}{}

		driveType := classifyDriveType(cleanMount, fstype)

		var total, free uint64
		var usedPct float64
		if usage, err := disk.UsageWithContext(ctx, cleanMount); err == nil && usage != nil {
			total = usage.Total
			free = usage.Free
			usedPct = usage.UsedPercent
		}

		readOnly := false
		for _, opt := range part.Opts {
			if strings.EqualFold(strings.TrimSpace(opt), "ro") {
				readOnly = true
				break
			}
		}

		result = append(result, domain.DriveInfo{
			ID:             cleanMount,
			Name:           formatDriveName(cleanMount),
			Type:           driveType,
			Path:           cleanMount,
			FileSystem:     part.Fstype,
			TotalBytes:     total,
			FreeBytes:      free,
			UsedPercentage: usedPct,
			Status:         domain.DriveStatusMounted,
			HasLibrary:     HasLibrary(cleanMount),
			ReadOnly:       readOnly,
		})
	}

	return result, nil
}

func classifyDriveType(mountPoint, fstype string) domain.DriveType {
	lowerMount := strings.ToLower(filepath.ToSlash(mountPoint))
	if strings.HasPrefix(lowerMount, "/run/media/") ||
		strings.HasPrefix(lowerMount, "/media/") ||
		strings.HasPrefix(lowerMount, "/volumes/") {
		return domain.DriveTypeExternal
	}
	switch fstype {
	case "nfs", "nfs4", "cifs", "smb", "smb3", "sshfs":
		return domain.DriveTypeNetwork
	default:
		return domain.DriveTypeInternal
	}
}

func formatDriveName(mountPoint string) string {
	base := filepath.Base(mountPoint)
	if base == "/" || base == "." || base == "" {
		return "System Drive"
	}
	return base
}
