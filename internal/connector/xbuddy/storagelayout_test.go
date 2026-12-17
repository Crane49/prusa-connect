package xbuddy_test

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/prusa3d/prusa-connect/internal/printer/simulator"
	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
)

// ht90Like is a printer that registers as the Prusa Pro HT90 does, by its type
// code and with no model header, and lays its storages out as the HT90 does:
// one internal storage, /local, and a USB drive shown as the folder /local/usb.
func ht90Like(unlisted bool, files []simulator.File) rigOption {
	return withPrinter(func(cfg *simulator.Config) {
		cfg.PrinterType = "6.1.0"
		cfg.Storages = []simulator.Storage{{Mountpoint: "/local", Type: "LOCAL", FreeSpace: 1 << 30}}
		cfg.UnlistedStorages = unlisted
		cfg.Files = files
	})
}

func storageNames(storages []connectorapi.Storage) []string {
	names := make([]string, 0, len(storages))
	for _, storage := range storages {
		names = append(names, storage.Name+":"+storage.Type)
	}

	return names
}

// The HT90's drive is reported as a storage named usb, and its internal
// storage beside it. A listing, a send and a job's path all read in that
// namespace, and the machine is addressed under the folder.
func TestAnHT90sDriveIsAStorage(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		rig := start(t, "MK4", withAutoRegistration, ht90Like(
			false,
			[]simulator.File{{Path: "/local/usb", Folder: true}, {Path: "/local/usb/part.gcode", Size: 4096}},
		))
		defer rig.stop(t)

		rig.connect(t)
		time.Sleep(time.Second)
		synctest.Wait()

		files := filesOf(t, rig.spy.inner)

		storages, err := files.Storages(rig.ctx)
		if err != nil {
			t.Fatal(err)
		}

		if got, want := storageNames(storages), []string{"local:LOCAL", "usb:USB"}; !slices.Equal(got, want) {
			t.Fatalf("the HT90 reports storages %v, want %v", got, want)
		}

		listing, err := files.List(rig.ctx, "usb")
		if err != nil {
			t.Fatalf("list usb: %v", err)
		}

		if !listingCarries(listing, "usb/part.gcode") {
			t.Errorf("usb lists %+v, want usb/part.gcode", listing.Entries)
		}

		if sendErr := uploadsOf(t, rig.spy.inner).Send(rig.ctx, connectorapi.Upload{
			Path: "usb/sent.gcode", Content: bytesContent{data: sampleFile(10_000)},
		}); sendErr != nil {
			t.Fatalf("send to the drive: %v", sendErr)
		}

		if sent, ok := rig.printer.LastTransfer(); !ok || sent.Path != "/local/usb/sent.gcode" {
			t.Errorf("the machine fetched %+v, want /local/usb/sent.gcode", sent)
		}

		root, err := files.List(rig.ctx, "")
		if err != nil {
			t.Fatal(err)
		}

		if !listingCarries(root, "usb") || !listingCarries(root, "local") {
			t.Errorf("the root lists %+v, want local and usb", root.Entries)
		}
	})
}

// An HT90 that answers its INFO with no storage list still has its internal
// storage and, while the folder lists, its drive. One without the folder has
// no drive.
func TestAnHT90WithNoStorageListKeepsItsStorages(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		files []simulator.File
		want  []string
	}{
		"with a drive": {
			[]simulator.File{{Path: "/local/usb", Folder: true}, {Path: "/local/usb/part.gcode", Size: 4096}},
			[]string{"local:LOCAL", "usb:USB"},
		},
		"without a drive": {[]simulator.File{{Path: "/local/part.gcode", Size: 4096}}, []string{"local:LOCAL"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				rig := start(t, "MK4", withAutoRegistration, ht90Like(true, tc.files))
				defer rig.stop(t)

				rig.connect(t)
				time.Sleep(time.Second)
				synctest.Wait()

				storages, err := filesOf(t, rig.spy.inner).Storages(rig.ctx)
				if err != nil {
					t.Fatal(err)
				}

				if got := storageNames(storages); !slices.Equal(got, tc.want) {
					t.Errorf("the HT90 reports storages %v, want %v", got, tc.want)
				}
			})
		})
	}
}

// The driver asks for the storages again on a root listing, and on the HT90
// that probes the drive's folder. During a load that ask is refused at once,
// without a place in the queue, and the drive is still reported.
func TestAnHT90KeepsItsDriveWhileItLoadsFilament(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		rig := start(t, "MK4", withAutoRegistration, withReceiveBuffer, withPrinter(func(cfg *simulator.Config) {
			cfg.PrinterType = "6.1.0"
			cfg.Storages = []simulator.Storage{{Mountpoint: "/local", Type: "LOCAL", FreeSpace: 1 << 30}}
			cfg.Files = []simulator.File{
				{Path: "/local/usb", Folder: true},
				{Path: "/local/usb/part.gcode", Size: 4096},
			}
			cfg.ToolTree, cfg.FilamentDuration = true, personAtThePrinter
		}))
		defer rig.stop(t)

		session := rig.connect(t)
		time.Sleep(2 * time.Second)
		synctest.Wait()

		loaded := loadInBackground(t, rig, session)
		files := filesOf(t, rig.spy.inner)

		started := time.Now()

		if _, err := files.List(rig.ctx, ""); err != nil {
			t.Fatalf("list the root during the load: %v", err)
		}

		if waited := time.Since(started); waited != 0 {
			t.Errorf("the root listing during a load answered after %v, want at once", waited)
		}

		storages, err := files.Storages(rig.ctx)
		if err != nil {
			t.Fatal(err)
		}

		if got, want := storageNames(storages), []string{"local:LOCAL", "usb:USB"}; !slices.Equal(got, want) {
			t.Errorf("during a load the HT90 reports storages %v, want %v", got, want)
		}

		if err = <-loaded; err != nil {
			t.Fatalf("load: %v", err)
		}
	})
}
