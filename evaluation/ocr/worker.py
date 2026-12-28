"""Optional PP-OCR engine for "recovername ocr --ocr-command".

    recovername ocr --ocr-command "python -P evaluation/ocr/worker.py small" PATH

Reads one JSON picture per line on standard input and answers with one JSON
object per line. Needs rapidocr and onnxruntime. The small models ship inside
the rapidocr package; for the others, give a folder of .onnx files as a second
argument or use .m3-ocr/models. It opens no network connection: every model path
is given explicitly and a missing file is an error.
"""

import base64
import json
import os
import sys
from pathlib import Path

os.environ.setdefault("OMP_NUM_THREADS", "1")
sys.path.insert(0, str(Path(__file__).resolve().parent))


def main(name="small", folder=None):
    out = os.fdopen(os.dup(1), "w")
    os.dup2(2, 1)  # libraries must not write into the protocol
    import numpy as np
    from PIL import Image

    import engines
    from engines import ENGINES

    engines.models = Path(folder) if folder else None
    name = {"small": "ppocr6-small", "tiny": "ppocr6-tiny", "latin": "ppocr5-latin", "gpu": "ppocr6-small-gpu"}[name]
    engine = None
    for line in sys.stdin:
        answer = dict(engine=name)
        try:
            engine = engine or ENGINES[name]()
            j = json.loads(line)
            pixels = np.frombuffer(base64.b64decode(j["pixels"]), np.uint8).reshape(j["height"], j["width"])
            answer["lines"] = engine(Image.fromarray(pixels))
        except Exception as e:
            print(type(e).__name__, e, file=sys.stderr)
            answer["error"] = type(e).__name__
        out.write(json.dumps(answer) + "\n")
        out.flush()


if __name__ == "__main__":
    main(*sys.argv[1:])
