package reporttest

import "encoding/binary"

// The record tags and the outcome bytes of a Gatling binary simulation.log.
const (
	runTag     byte = 0
	requestTag byte = 1
	userTag    byte = 2
	groupTag   byte = 3
	errorTag   byte = 4

	failed    byte = 0
	succeeded byte = 1
)

// The entries of the string table of a BinaryLog, in the order it introduces
// them.
const (
	groupName int32 = iota + 1
	okName
	noMessage
	failedName
	failure
)

// BinaryLog returns a Gatling 3.15.1 binary simulation.log: two requests that
// introduce every string, and then, rounds times, one virtual user that starts,
// makes a successful and a failed request inside one group, leaves the group
// once successfully and once not, meets an error and ends. That is every record
// kind and both outcomes of a request and of a group.
//
// A binary log writes each string once and refers back to it afterwards, so it
// cannot be repeated byte for byte as Replay repeats a text log.
func BinaryLog(rounds int) []byte {
	log := appendText([]byte{runTag}, "3.15.1")
	log = appendText(log, "reporttest.Simulation")
	log = binary.BigEndian.AppendUint64(log, 1_788_670_094_356)
	log = appendText(log, "")
	log = appendInts(log, 1)
	log = appendText(log, "reporttest")
	log = appendInts(log, 0)

	log = appendInts(append(log, requestTag), 1)
	log = introduce(log, groupName, "outer")
	log = introduce(log, okName, "GET /ok")
	log = append(appendInts(log, 1, 2), succeeded)
	log = introduce(log, noMessage, "")

	log = appendInts(append(log, requestTag), 1)
	log = appendInts(log, -groupName)
	log = introduce(log, failedName, "GET /failed")
	log = append(appendInts(log, 3, 4), failed)
	log = introduce(log, failure, "status 500")

	for round := range rounds {
		at := int32(10 * (round + 1))
		end := at + 9

		log = appendUser(log, 1, at)
		log = append(appendInts(append(log, requestTag), 1, -groupName, -okName, at, end), succeeded)
		log = appendInts(log, -noMessage)
		log = append(appendInts(append(log, requestTag), 1, -groupName, -failedName, at, end), failed)
		log = appendInts(log, -failure)
		log = append(appendInts(append(log, groupTag), 1, -groupName, at, end, end-at), succeeded)
		log = append(appendInts(append(log, groupTag), 1, -groupName, at, end, end-at), failed)
		log = appendInts(append(log, errorTag), -failure, end)
		log = appendUser(log, 0, end)
	}

	return log
}

func appendInts(log []byte, values ...int32) []byte {
	for _, v := range values {
		log = binary.BigEndian.AppendUint32(log, uint32(v))
	}

	return log
}

// appendText appends a string as the format writes it: its length, its bytes and
// the Latin-1 coder, which the empty string does without.
func appendText(log []byte, s string) []byte {
	log = appendInts(log, int32(len(s)))
	if s == "" {
		return log
	}

	return append(append(log, s...), 0)
}

func introduce(log []byte, entry int32, s string) []byte {
	return appendText(appendInts(log, entry), s)
}

func appendUser(log []byte, started byte, at int32) []byte {
	return appendInts(append(appendInts(append(log, userTag), 0), started), at)
}
