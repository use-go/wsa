package h264

import "github.com/Eyevinn/mp4ff/avc"

const (
	NalType_slice    = 1
	NalType_dpa      = 2
	NalType_dpb      = 3
	NalType_dpc      = 4
	NalType_idr      = 5
	NalType_sei      = 6
	NalType_sps      = 7
	NalType_pps      = 8
	NalType_aud      = 9
	NalType_eoseq    = 10
	NalType_eostream = 11
	NalType_fill     = 12
)

func ParseSPS(sps []byte) (width, height, fps int) {
	parsed, err := avc.ParseSPSNALUnit(sps, true)
	if err != nil {
		return 0, 0, 0
	}
	width = int(parsed.Width)
	height = int(parsed.Height)
	if parsed.VUI != nil && parsed.VUI.TimingInfoPresentFlag && parsed.VUI.NumUnitsInTick != 0 {
		fps = int(parsed.VUI.TimeScale / (2 * parsed.VUI.NumUnitsInTick))
	}
	return width, height, fps
}

func EmulationPrevention(src []byte) (ret []byte) {
	size := len(src)
	tmpLen := size
	for i := 0; i < tmpLen-2; i++ {
		if (src[i] == 0) && (src[i+1] == 0) && (src[i+2] == 3) {
			for j := i + 2; j < tmpLen-1; j++ {
				src[j] = src[j+1]
			}
			size--
		}
	}
	ret = make([]byte, size)
	copy(ret, src)
	return ret
}

// default only one sps pps
func GetSpsPpsFromAVC(avc []byte) (sps, pps []byte) {
	spsSize := ((int(avc[6]) << 8) | (int(avc[7])))
	sps = make([]byte, spsSize)
	copy(sps, avc[8:8+spsSize])
	cur := 8 + spsSize
	cur++
	ppsSize := ((int(avc[cur]) << 8) | (int(avc[cur+1])))
	cur += 2
	pps = make([]byte, ppsSize)
	copy(pps, avc[cur:cur+ppsSize])
	return

}
