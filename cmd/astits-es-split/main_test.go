package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/asticode/go-astits"
	"github.com/stretchr/testify/assert"
)

func TestSplit_PreservesPayloads(t *testing.T) {
	const pid = 0x100
	dir := t.TempDir()
	input := filepath.Join(dir, "in.ts")
	output := filepath.Join(dir, "out")

	// Short payloads leave stuffing in the source adaptation field
	payloads := [][]byte{
		bytes.Repeat([]byte("a"), 1000),
		bytes.Repeat([]byte("b"), 100), // no PTS: the PCR is dropped and the packet gets spare space
		bytes.Repeat([]byte("c"), 1000),
		bytes.Repeat([]byte("d"), 5), // no room for the PES header next to the stuffing
		bytes.Repeat([]byte("e"), 1000),
	}

	var buf bytes.Buffer
	mux := astits.NewMuxer(context.Background(), &buf)
	assert.NoError(t, mux.AddElementaryStream(astits.PMTElementaryStream{ElementaryPID: pid, StreamType: astits.StreamTypeH264Video}))
	mux.SetPCRPID(pid)
	for i, p := range payloads {
		header := &astits.PESOptionalHeader{PTSDTSIndicator: astits.PTSDTSIndicatorOnlyPTS, PTS: &astits.ClockReference{Base: 90000}}
		var af *astits.PacketAdaptationField
		if i == 1 {
			header = &astits.PESOptionalHeader{}
			af = &astits.PacketAdaptationField{HasPCR: true, PCR: &astits.ClockReference{Base: 90000}}
		}
		_, err := mux.WriteData(&astits.MuxerData{
			PID:             pid,
			AdaptationField: af,
			PES:             &astits.PESData{Data: p, Header: &astits.PESHeader{OptionalHeader: header}},
		})
		assert.NoError(t, err)
	}
	assert.NoError(t, os.WriteFile(input, buf.Bytes(), 0o600))

	args, commandLine := os.Args, flag.CommandLine
	defer func() { os.Args, flag.CommandLine = args, commandLine }()
	os.Args = []string{"astits-es-split", input, "-o", output}
	flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ExitOnError)
	main()

	f, err := os.Open(filepath.Join(output, "256.ts"))
	if !assert.NoError(t, err) {
		return
	}
	defer f.Close()

	var got [][]byte
	dmx := astits.NewDemuxer(context.Background(), f)
	for {
		d, err := dmx.NextData()
		if err != nil {
			assert.True(t, errors.Is(err, astits.ErrNoMorePackets), err)
			break
		}
		if d.PES != nil {
			got = append(got, d.PES.Data)
		}
	}
	assert.Equal(t, payloads, got)
}
