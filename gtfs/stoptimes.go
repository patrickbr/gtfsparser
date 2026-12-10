// Copyright 2023 Patrick Brosi
// Authors: info@patrickbrosi.de
//
// Use of this source code is governed by a GPL v2
// license that can be found in the LICENSE file

package gtfs

import (
	"math"
	"time"
)

const MaxStopSequence = (1 << 20) - 1
const MaxHour = (1 << 8) - 1
const MaxStayTime = (1 << 17) - 1 - 3

const (
	// seqpudo:
	//   0-19  stop_sequence (max 2^20 - 1!)
	//   20    set if NOT a timepoint
	//   21-28  PU/DO
	//   29-31  upper 3 bits of second
	seqMask    = uint32(1<<20) - 1
	noTpBit    = uint32(1) << 20
	pudoShift  = 21
	secHiShift = 29

	// times:
	//   0- 8  hour (max 255)
	//   9-14  minute (max 63)
	//   15-31 stay time in station, special values:
	//          0x1FFFD = both arrival and departure empty
	//          0x1FFFE = departure empty; hour/min/sec = arrival
	//          0x1FFFF = arrival empty;   hour/min/sec = departure
	//  NOTE: this means we have a max of roughly 36h of staytime!
	//        (this is checked during parsing, but not during manual set)
	hourMask       = uint32(1<<9) - 1
	minShift       = 9
	minMask        = uint32(1<<6) - 1
	stayShift     = 15
	stayMask      = uint32(1<<17) - 1
	emptyBoth      = uint32(0x1FFFD)
	emptyDeparture = uint32(0x1FFFE)
	emptyArrival   = uint32(0x1FFFF)

	secLoMask = uint32(0x7)
)

// A StopTime is a single stop with times on a trip
type StopTime struct {
	times               uint32  // formatted like described above
	seqpudo             uint32  // formatted like described above
	shape_dist_traveled float32 // distance + lower 3 bits of second
	headsign_idx        uint32  // pointer into the package-wide headsign idx
	stop                *Stop
}

// StopTimes group multiple StopTime objects
type StopTimes []StopTime

// Time is a simple GTFS time type
type Time struct {
	Hour   int16
	Minute int8
	Second int8
}

func (st *StopTime) second() int8 {
	hi := (st.seqpudo >> secHiShift) & 0x7
	lo := math.Float32bits(st.shape_dist_traveled) & secLoMask
	return int8(hi<<3 | lo)
}

func (st *StopTime) setSecond(s int8) {
	sec := uint32(s)
	st.seqpudo = (st.seqpudo &^ (uint32(0x7) << secHiShift)) | ((sec >> 3) << secHiShift)
	b := math.Float32bits(st.shape_dist_traveled)
	st.shape_dist_traveled = math.Float32frombits((b &^ secLoMask) | (sec & secLoMask))
}

func secondsToTime(secs int) Time {
	return Time{
		Hour:   int16(secs / 3600),
		Minute: int8(secs % 3600 / 60),
		Second: int8(secs % 60),
	}
}

func (st *StopTime) Arrival_time() Time {
	stay := (st.times >> stayShift) & stayMask
	if stay == emptyArrival || stay == emptyBoth {
		return Time{Hour: -1, Minute: -1, Second: -1}
	}
	h := st.times & hourMask
	m := (st.times >> minShift) & minMask
	return Time{Hour: int16(h), Minute: int8(m), Second: st.second()}
}

func (st *StopTime) SetArrival_time(t Time) {
	if t.Empty() {
		stay := (st.times >> stayShift) & stayMask
		switch stay {
		case emptyDeparture:
			st.times = (st.times &^ (stayMask << stayShift)) | (emptyBoth << stayShift)
		case emptyBoth:
		default:
			dep := st.Departure_time()
			if dep.Empty() {
				st.times = (st.times &^ (stayMask << stayShift)) | (emptyBoth << stayShift)
			} else {
				depH := uint32(dep.Hour) & hourMask
				depM := uint32(dep.Minute) & minMask
				st.times = (st.times &^ (hourMask | (minMask << minShift) | (stayMask << stayShift)))
				st.times |= depH | (depM << minShift) | (emptyArrival << stayShift)
				st.setSecond(dep.Second)
			}
		}
		return
	}
	stay := (st.times >> stayShift) & stayMask
	h := uint32(t.Hour) & hourMask
	m := uint32(t.Minute) & minMask
	switch stay {
	case emptyArrival:
		dep := st.Departure_time()
		st.times = (st.times &^ (hourMask | (minMask << minShift))) | h | (m << minShift)
		st.setSecond(t.Second)
		arrSec := int(t.Hour)*3600 + int(t.Minute)*60 + int(t.Second)
		depSec := int(dep.Hour)*3600 + int(dep.Minute)*60 + int(dep.Second)
		st.times = (st.times &^ (stayMask << stayShift)) | ((uint32(depSec-arrSec) & stayMask) << stayShift)
	case emptyBoth:
		st.times = (st.times &^ (hourMask | (minMask << minShift) | (stayMask << stayShift)))
		st.times |= h | (m << minShift) | (emptyDeparture << stayShift)
		st.setSecond(t.Second)
	default:
		st.times = (st.times &^ (hourMask | (minMask << minShift))) | h | (m << minShift)
		st.setSecond(t.Second)
	}
}

func (st *StopTime) Departure_time() Time {
	stay := (st.times >> stayShift) & stayMask
	if stay == emptyDeparture || stay == emptyBoth {
		return Time{Hour: -1, Minute: -1, Second: -1}
	}
	h := st.times & hourMask
	m := (st.times >> minShift) & minMask
	if stay == emptyArrival {
		return Time{Hour: int16(h), Minute: int8(m), Second: st.second()}
	}
	arrSec := int(h)*3600 + int(m)*60 + int(st.second())
	return secondsToTime(arrSec + int(stay))
}

func (st *StopTime) SetDeparture_time(t Time) {
	if t.Empty() {
		stay := (st.times >> stayShift) & stayMask
		switch stay {
		case emptyArrival:
			st.times = (st.times &^ (stayMask << stayShift)) | (emptyBoth << stayShift)
		case emptyBoth:
		default:
			st.times = (st.times &^ (stayMask << stayShift)) | (emptyDeparture << stayShift)
		}
		return
	}
	stay := (st.times >> stayShift) & stayMask
	switch stay {
	case emptyArrival:
		depH := uint32(t.Hour) & hourMask
		depM := uint32(t.Minute) & minMask
		st.times = (st.times &^ (hourMask | (minMask << minShift))) | depH | (depM << minShift)
		st.setSecond(t.Second)
	case emptyBoth:
		depH := uint32(t.Hour) & hourMask
		depM := uint32(t.Minute) & minMask
		st.times = (st.times &^ (hourMask | (minMask << minShift) | (stayMask << stayShift)))
		st.times |= depH | (depM << minShift) | (emptyArrival << stayShift)
		st.setSecond(t.Second)
	default:
		h := st.times & hourMask
		m := (st.times >> minShift) & minMask
		arrSec := int(h)*3600 + int(m)*60 + int(st.second())
		depSec := int(t.Hour)*3600 + int(t.Minute)*60 + int(t.Second)
		st.times = (st.times &^ (stayMask << stayShift)) | ((uint32(depSec-arrSec) & stayMask) << stayShift)
	}
}

func (st *StopTime) Stop() *Stop     { return st.stop }
func (st *StopTime) SetStop(s *Stop) { st.stop = s }

func (st *StopTime) Sequence() int {
	return int(st.seqpudo & seqMask)
}

func (st *StopTime) SetSequence(seq int) {
	st.seqpudo = (st.seqpudo &^ seqMask) | (uint32(seq) & seqMask)
}

func (st *StopTime) Headsign() *string {
	if st.headsign_idx == 0 {
		return nil
	}
	return getHeadsign(st.headsign_idx)
}

func (st *StopTime) SetHeadsign(hs *string) {
	if hs == nil {
		st.headsign_idx = 0
		return
	}
	st.headsign_idx = internHeadsign(*hs)
}

func (st *StopTime) pudo() uint8 {
	return uint8((st.seqpudo >> pudoShift) & 0xff)
}

func (st *StopTime) setPudo(v uint8) {
	st.seqpudo = (st.seqpudo &^ (uint32(0xff) << pudoShift)) | (uint32(v) << pudoShift)
}

func (st *StopTime) Pickup_type() uint8        { return st.pudo() & 0x3 }
func (st *StopTime) SetPickup_type(put uint8)  { st.setPudo(st.pudo() | put) }
func (st *StopTime) Drop_off_type() uint8      { return (st.pudo() & (0x3 << 2)) >> 2 }
func (st *StopTime) SetDrop_off_type(dot uint8) { st.setPudo(st.pudo() | (dot << 2)) }
func (st *StopTime) Continuous_pickup() uint8        { return (st.pudo() & (0x3 << 4)) >> 4 }
func (st *StopTime) SetContinuous_pickup(cp uint8)   { st.setPudo(st.pudo() | (cp << 4)) }
func (st *StopTime) Continuous_drop_off() uint8      { return (st.pudo() & (0x3 << 6)) >> 6 }
func (st *StopTime) SetContinuous_drop_off(cdo uint8) { st.setPudo(st.pudo() | (cdo << 6)) }

func (st *StopTime) Shape_dist_traveled() float32 {
	return math.Float32frombits(math.Float32bits(st.shape_dist_traveled) &^ secLoMask)
}

func (st *StopTime) SetShape_dist_traveled(d float32) {
	secLo := math.Float32bits(st.shape_dist_traveled) & secLoMask
	st.shape_dist_traveled = math.Float32frombits(math.Float32bits(d) &^ secLoMask | secLo)
}

func (st *StopTime) Timepoint() bool { return st.seqpudo&noTpBit == 0 }
func (st *StopTime) SetTimepoint(tp bool) {
	if tp {
		st.seqpudo &= ^noTpBit
	} else {
		st.seqpudo |= noTpBit
	}
}

func (stopTimes StopTimes) Len() int { return len(stopTimes) }
func (stopTimes StopTimes) Less(i, j int) bool {
	return stopTimes[i].Sequence() < stopTimes[j].Sequence()
}
func (stopTimes StopTimes) Swap(i, j int) {
	stopTimes[i], stopTimes[j] = stopTimes[j], stopTimes[i]
}

// Empty returns true if the Time is 'empty' - null
func (a Time) Empty() bool {
	return a.Hour == -1 && a.Minute == -1 && a.Second == -1
}

// Equals returns true if two Time objects are exactly the same
func (a Time) Equals(b Time) bool {
	return a.Hour == b.Hour && a.Minute == b.Minute && a.Second == b.Second
}

func (a Time) Minus(b Time) int {
	return a.SecondsSinceMidnight() - b.SecondsSinceMidnight()
}

// SecondsSinceMidnight returns the number of seconds since midnight
func (a Time) SecondsSinceMidnight() int {
	return int(a.Hour)*3600 + int(a.Minute)*60 + int(a.Second)
}

// GetLocationTime returns the time.Time of the gtfs time on a certain
// date, for a certain agency (which itself holds a timezone)
func (a Time) GetLocationTime(d Date, agency *Agency) time.Time {
	loc := agency.Timezone.GetLocation()
	if loc == nil {
		panic("Don't know timezone " + agency.Timezone.GetTzString())
	}
	return time.Date(int(d.Year()), time.Month(d.Month()), int(d.Day()), int(a.Hour), int(a.Minute), int(a.Second), 0, loc)
}

// HasDistanceTraveled returns true if this StopTime has a measurement
func (s StopTime) HasDistanceTraveled() bool {
	return !math.IsNaN(float64(s.Shape_dist_traveled()))
}
