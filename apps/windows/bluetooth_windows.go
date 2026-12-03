package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"unsafe"

	wr "github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/sys/windows"
)

var (
	btAPI            = windows.NewLazySystemDLL("BluetoothApis.dll")
	findDevice       = btAPI.NewProc("BluetoothFindFirstDevice")
	nextDevice       = btAPI.NewProc("BluetoothFindNextDevice")
	endDeviceSearch  = btAPI.NewProc("BluetoothFindDeviceClose")
	socketAPI        = windows.NewLazySystemDLL("ws2_32.dll")
	connectBluetooth = socketAPI.NewProc("connect")
	bluetoothSend    = socketAPI.NewProc("send")
	bluetoothRecv    = socketAPI.NewProc("recv")
	lastSocketError  = socketAPI.NewProc("WSAGetLastError")
)

type BluetoothDevice struct {
	Address string
	Name    string
}

type deviceSearch struct {
	Size                                                   uint32
	Authenticated, Remembered, Unknown, Connected, Inquiry int32
	Timeout                                                byte
	Radio                                                  windows.Handle
}

type deviceInfo struct {
	Size                                 uint32
	Address                              uint64
	Class                                uint32
	Connected, Remembered, Authenticated int32
	LastSeen, LastUsed                   windows.Systemtime
	Name                                 [248]uint16
}

func (*Desktop) BluetoothDevices() ([]BluetoothDevice, error) {
	search := deviceSearch{Authenticated: 1}
	search.Size = uint32(unsafe.Sizeof(search))
	var device deviceInfo
	device.Size = uint32(unsafe.Sizeof(device))
	handle, _, err := findDevice.Call(uintptr(unsafe.Pointer(&search)), uintptr(unsafe.Pointer(&device)))
	if handle == 0 {
		if errors.Is(err, windows.ERROR_NO_MORE_ITEMS) {
			return nil, nil
		}
		return nil, fmt.Errorf("Could not list paired Bluetooth devices: %w", err)
	}
	defer endDeviceSearch.Call(handle)
	var devices []BluetoothDevice
	for {
		devices = append(devices, BluetoothDevice{fmt.Sprintf("%012X", device.Address), windows.UTF16ToString(device.Name[:])})
		more, _, _ := nextDevice.Call(handle, uintptr(unsafe.Pointer(&device)))
		if more == 0 {
			break
		}
	}
	return devices, nil
}

type rfcomm windows.Handle

func socketError() error {
	code, _, _ := lastSocketError.Call()
	return windows.Errno(code)
}

func (s rfcomm) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	n, _, _ := bluetoothRecv.Call(uintptr(s), uintptr(unsafe.Pointer(&p[0])), uintptr(len(p)), 0)
	if int32(n) < 0 {
		return 0, socketError()
	}
	if n == 0 {
		return 0, io.EOF
	}
	return int(n), nil
}

func (s rfcomm) Write(p []byte) (int, error) {
	for sent := 0; sent < len(p); {
		n, _, _ := bluetoothSend.Call(uintptr(s), uintptr(unsafe.Pointer(&p[sent])), uintptr(len(p)-sent), 0)
		if int32(n) < 0 {
			return sent, socketError()
		}
		if n == 0 {
			return sent, io.ErrShortWrite
		}
		sent += int(n)
	}
	return len(p), nil
}

func (d *Desktop) SendBluetooth(address string) error {
	devices, err := d.BluetoothDevices()
	if err != nil {
		return err
	}
	var radio uint64
	for _, device := range devices {
		if address == device.Address {
			_, _ = fmt.Sscanf(address, "%x", &radio)
			break
		}
	}
	if radio == 0 {
		return errors.New("Select a paired phone.")
	}
	path, err := wr.OpenFileDialog(d.ctx, wr.OpenDialogOptions{Title: "Choose a file to send over Bluetooth"})
	if err != nil || path == "" {
		return err
	}
	return sendBluetoothFile(radio, path)
}

func sendBluetoothFile(radio uint64, path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	name := filepath.Base(path)
	if !info.Mode().IsRegular() || info.Size() > 100<<20 || len(name) > 1024 {
		return errors.New("Choose a regular file up to 100 MiB.")
	}
	var data windows.WSAData
	if err := windows.WSAStartup(0x0202, &data); err != nil {
		return err
	}
	defer windows.WSACleanup()
	fd, err := windows.Socket(32, windows.SOCK_STREAM, 3) // AF_BTH, BTHPROTO_RFCOMM.
	if err != nil {
		return err
	}
	defer windows.Closesocket(fd)
	const sendTimeout = 0x1005 // SO_SNDTIMEO from winsock2.h.
	for _, option := range []int{windows.SO_RCVTIMEO, sendTimeout} {
		if err := windows.SetsockoptInt(fd, windows.SOL_SOCKET, option, 90000); err != nil {
			return err
		}
	}
	// ws2bth.h packs SOCKADDR_BTH on one-byte boundaries. The service UUID
	// resolves the Android listener's RFCOMM channel without a fixed port.
	var addr [30]byte
	binary.LittleEndian.PutUint16(addr[:2], 32)
	binary.LittleEndian.PutUint64(addr[2:10], radio)
	copy(addr[10:26], []byte{0x5a, 0x43, 0x22, 0xe1, 0x66, 0x99, 0x04, 0x4b, 0xb7, 0xc1, 0x35, 0xe1, 0x91, 0xb6, 0x1b, 0x70})
	result, _, _ := connectBluetooth.Call(uintptr(fd), uintptr(unsafe.Pointer(&addr[0])), uintptr(len(addr)))
	if int32(result) < 0 {
		return fmt.Errorf("Open Receive via Bluetooth on the phone and try again: %w", socketError())
	}
	socket := rfcomm(fd)
	var header [14]byte
	copy(header[:4], "LBB1")
	binary.BigEndian.PutUint16(header[4:6], uint16(len(name)))
	binary.BigEndian.PutUint64(header[6:14], uint64(info.Size()))
	if _, err := socket.Write(header[:]); err != nil {
		return err
	}
	if _, err := socket.Write([]byte(name)); err != nil {
		return err
	}
	var reply [1]byte
	if _, err := io.ReadFull(socket, reply[:]); err != nil || reply[0] != 1 {
		return errors.New("The phone did not accept the file.")
	}
	if _, err := io.CopyN(socket, file, info.Size()); err != nil {
		return err
	}
	if _, err := io.ReadFull(socket, reply[:]); err != nil || reply[0] != 1 {
		return errors.New("The phone did not confirm the save.")
	}
	return nil
}
