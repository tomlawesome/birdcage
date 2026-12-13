package poisoner

import (
	"context"
	"encoding/json"
	"net"
	"testing"
)

// TestAlertPortsAreTheProtocolsNotTheEphemeralOne is issue #242: a poisoner
// alert's dst_port is the protocol's own port (5355 LLMNR, 137 NBT-NS, 5353
// mDNS), never the canary's random outgoing query port, and src_port stays
// the port the answer came from.
//
// It runs the real path -- collectAnswers reading a reply on a loopback query
// socket, then encode -- for each protocol, the way
// TestCollectAnswersCatchesAFakePoisoner does for LLMNR alone.
func TestAlertPortsAreTheProtocolsNotTheEphemeralOne(t *testing.T) {
	nbnsName, err := encodeNBNSName("FS-LON-02", nbnsSuffixWorkstation)
	if err != nil {
		t.Fatalf("encodeNBNSName: %v", err)
	}
	dnsQuestion := []byte{
		0x09, 'f', 's', '-', 'l', 'o', 'n', '-', '0', '2', 0x00,
		0x00, 0x01, 0x00, 0x01,
	}
	nbnsReply := append([]byte{
		0x04, 0xd2, 0x85, 0x00, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x00,
	}, nbnsName...)

	tests := []struct {
		name     string
		proto    Protocol
		id       uint16
		reply    []byte
		wantPort int
	}{
		{"llmnr", ProtocolLLMNR, 0x4d2, dnsResponse(0x4d2, dnsQuestion, 1), 5355},
		{"nbt-ns", ProtocolNBNS, 0x4d2, nbnsReply, 137},
		{"mdns", ProtocolMDNS, mdnsQueryID, dnsResponse(mdnsQueryID, dnsQuestion, 1), 5353},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// The canary's query socket: a random outgoing port, standing in
			// for the one a real burst sends from (e.g. 49731).
			ours, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
			if err != nil {
				t.Fatalf("open the query socket: %v", err)
			}
			defer func() { _ = ours.Close() }()
			ephemeral := ours.LocalAddr().(*net.UDPAddr).Port
			if ephemeral == tc.wantPort {
				t.Skipf("the OS handed out the protocol port %d as the ephemeral one", ephemeral)
			}

			poisonerConn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
			if err != nil {
				t.Fatalf("open the poisoner's socket: %v", err)
			}
			defer func() { _ = poisonerConn.Close() }()
			sourcePort := poisonerConn.LocalAddr().(*net.UDPAddr).Port

			if _, err := poisonerConn.WriteToUDP(tc.reply, ours.LocalAddr().(*net.UDPAddr)); err != nil {
				t.Fatalf("the poisoner could not answer: %v", err)
			}

			record := asked{name: "fs-lon-02", proto: tc.proto, ids: map[uint16]struct{}{tc.id: {}}}
			answers, err := collectAnswers(context.Background(), []querySocket{{conn: ours}}, record, "", replyWindow)
			if err != nil {
				t.Fatalf("collectAnswers: %v", err)
			}
			if len(answers) != 1 {
				t.Fatalf("got %d answers, want 1", len(answers))
			}

			raw, err := encode(answers[0], "canary", stamp)
			if err != nil {
				t.Fatalf("encode: %v", err)
			}
			var ev struct {
				DstPort int `json:"dst_port"`
				SrcPort int `json:"src_port"`
			}
			if err := json.Unmarshal(raw, &ev); err != nil {
				t.Fatalf("the emitted event does not parse: %v", err)
			}
			if ev.DstPort != tc.wantPort {
				t.Errorf("dst_port = %d, want %d (the %s port, not the canary's ephemeral %d)",
					ev.DstPort, tc.wantPort, tc.proto, ephemeral)
			}
			if ev.SrcPort != sourcePort {
				t.Errorf("src_port = %d, want %d (the port the answer came from)", ev.SrcPort, sourcePort)
			}
		})
	}
}
