#pragma once
#include <mferror.h>

// NOTACCEPTING leaves the input unconsumed. Keep that same sample alive
// while fetching pending output, then retry it rather than skipping a frame.
template<class Submit, class Drain>
HRESULT submitDecoderInput(Submit submit, Drain drain, int& output) {
    HRESULT hr = submit();
    if (hr == MF_E_NOTACCEPTING) {
        output = drain();
        if (output < 0)
            return E_FAIL;
        hr = submit();
    }
    return hr;
}
