#!/usr/bin/env python3
"""
Raven-Go 场景包模型训练脚本

从 YOLO fine-tune Notebook 提取的统一训练入口，支持：
1. 数据集格式转换（COCO JSON → YOLO TXT）
2. 模型训练（ultralytics YOLO fine-tune）
3. ONNX 导出（用于 raven-go 推理引擎）
4. 模型注册到平台（通过 API）

用法:
    python train.py --scenario different_blood_cell_type_counting --data ./datasets/blood_cell/data.yaml
    python train.py --scenario fire_detection --data ./datasets/fire/data.yaml --model-size s --epochs 100
"""

import argparse
import json
import os
import shutil
import sys
from pathlib import Path

try:
    from ultralytics import YOLO
except ImportError:
    print("Error: ultralytics not installed. Run: pip install ultralytics")
    sys.exit(1)


# ── 场景配置表 ──────────────────────────────────────────────────────────────

SCENARIO_CONFIGS = {
    "different_blood_cell_type_counting": {
        "model_variant": "yolo11m-seg.pt",
        "task": "segment",
        "default_epochs": 300,
        "default_imgsz": 640,
        "classes": ["RBC", "WBC", "Platelet"],
        "export_model_id": "yolo26m-blood-cell",
    },
    "fire_detection": {
        "model_variant": "yolo11m.pt",
        "task": "detect",
        "default_epochs": 200,
        "default_imgsz": 640,
        "classes": ["fire", "smoke"],
        "export_model_id": "yolo26m-fire-detect",
    },
    "pill_counting": {
        "model_variant": "yolo11m.pt",
        "task": "detect",
        "default_epochs": 200,
        "default_imgsz": 640,
        "classes": ["pill_type_a", "pill_type_b", "pill_type_c"],
        "export_model_id": "yolo26m-pill-count",
    },
    "ppe_detection": {
        "model_variant": "yolo11m.pt",
        "task": "detect",
        "default_epochs": 200,
        "default_imgsz": 640,
        "classes": ["helmet", "vest", "gloves", "person"],
        "export_model_id": "yolo26m-ppe-detect",
    },
    "parking_space_monitoring": {
        "model_variant": "yolo11m.pt",
        "task": "detect",
        "default_epochs": 200,
        "default_imgsz": 640,
        "classes": ["car", "empty_space"],
        "export_model_id": "yolo26m-parking",
    },
    "athlete_speed": {
        "model_variant": "yolo11m.pt",
        "task": "detect",
        "default_epochs": 150,
        "default_imgsz": 640,
        "classes": ["person", "athlete"],
        "export_model_id": "yolo26m-athlete",
    },
    "patient_fall_detection": {
        "model_variant": "yolo11m-pose.pt",
        "task": "pose",
        "default_epochs": 200,
        "default_imgsz": 640,
        "classes": ["person"],
        "export_model_id": "yolo26m-pose-fall",
    },
    "intrusion_detection": {
        "model_variant": "yolo11m.pt",
        "task": "detect",
        "default_epochs": 200,
        "default_imgsz": 640,
        "classes": ["person"],
        "export_model_id": "yolo26m-intrusion",
    },
    "plate_recognition": {
        "model_variant": "yolo11m.pt",
        "task": "detect",
        "default_epochs": 200,
        "default_imgsz": 640,
        "classes": ["plate"],
        "export_model_id": "yolo26m-plate",
    },
    "crowd_analysis": {
        "model_variant": "yolo11m.pt",
        "task": "detect",
        "default_epochs": 200,
        "default_imgsz": 640,
        "classes": ["person"],
        "export_model_id": "yolo26m-crowd",
    },
}


def train(scenario: str, data_yaml: str, model_size: str, epochs: int, imgsz: int, device: str):
    """执行模型训练"""
    cfg = SCENARIO_CONFIGS[scenario]
    if cfg is None:
        print(f"Unknown scenario: {scenario}")
        print(f"Available: {list(SCENARIO_CONFIGS.keys())}")
        sys.exit(1)

    # 选择模型变体
    model_file = cfg["model_variant"]
    if model_size:
        # 替换模型大小: yolo11m.pt → yolo11s.pt
        base = model_file.replace(".pt", "")
        base = base[:-1] + model_size  # replace last char
        model_file = base + ".pt"

    print(f"=== Training Scenario: {scenario} ===")
    print(f"  Model: {model_file}")
    print(f"  Data: {data_yaml}")
    print(f"  Epochs: {epochs}")
    print(f"  Image size: {imgsz}")
    print(f"  Device: {device}")

    # 加载模型
    model = YOLO(model_file)

    # 训练
    results = model.train(
        data=data_yaml,
        epochs=epochs,
        imgsz=imgsz,
        batch=-1,  # auto batch
        device=device,
        workers=4,
        project=f"runs/{scenario}",
        name="train",
    )

    print(f"\nTraining complete. Results saved to runs/{scenario}/train/")
    return model


def export_onnx(scenario: str, imgsz: int = 640):
    """导出训练好的模型为 ONNX 格式"""
    cfg = SCENARIO_CONFIGS[scenario]
    best_pt = Path(f"runs/{scenario}/train/weights/best.pt")

    if not best_pt.exists():
        print(f"Error: best.pt not found at {best_pt}")
        sys.exit(1)

    print(f"\n=== Exporting ONNX for {scenario} ===")
    model = YOLO(str(best_pt))
    onnx_path = model.export(
        format="onnx",
        imgsz=imgsz,
        simplify=True,
        opset=17,
    )

    # 复制到 models/ 目录
    models_dir = Path("models")
    models_dir.mkdir(exist_ok=True)
    model_id = cfg["export_model_id"]
    dest = models_dir / f"{model_id}.onnx"

    if isinstance(onnx_path, str):
        src = Path(onnx_path)
    else:
        src = Path(onnx_path)

    shutil.copy2(src, dest)
    print(f"ONNX model exported to: {dest}")

    # 生成模型元数据
    meta = {
        "model_id": model_id,
        "task": cfg["task"],
        "classes": cfg["classes"],
        "imgsz": imgsz,
        "scenario": scenario,
        "source": str(src),
        "onnx_path": str(dest),
    }
    meta_path = models_dir / f"{model_id}.json"
    with open(meta_path, "w", encoding="utf-8") as f:
        json.dump(meta, f, indent=2, ensure_ascii=False)
    print(f"Model metadata saved to: {meta_path}")

    return dest


def validate(scenario: str, source: str = None, conf: float = 0.25):
    """使用训练好的模型进行推理验证"""
    cfg = SCENARIO_CONFIGS[scenario]
    best_pt = Path(f"runs/{scenario}/train/weights/best.pt")

    if not best_pt.exists():
        print(f"Error: best.pt not found at {best_pt}")
        sys.exit(1)

    model = YOLO(str(best_pt))

    if source:
        results = model.predict(source=source, conf=conf, save=True)
        print(f"Validation results saved to: runs/{scenario}/predict/")
    else:
        # 使用验证集
        results = model.val()
        print(f"Validation metrics:")
        print(f"  mAP50: {results.box.map50:.4f}")
        print(f"  mAP50-95: {results.box.map:.4f}")


def main():
    parser = argparse.ArgumentParser(description="Raven-Go Scene Package Model Training")
    subparsers = parser.add_subparsers(dest="command", help="Command to run")

    # train command
    train_parser = subparsers.add_parser("train", help="Train a model for a scenario")
    train_parser.add_argument("--scenario", required=True, choices=list(SCENARIO_CONFIGS.keys()),
                              help="Scenario name")
    train_parser.add_argument("--data", required=True, help="Path to dataset YAML file")
    train_parser.add_argument("--model-size", default=None, help="Model size override (n/s/m/l/x)")
    train_parser.add_argument("--epochs", type=int, default=None, help="Number of training epochs")
    train_parser.add_argument("--imgsz", type=int, default=640, help="Image size")
    train_parser.add_argument("--device", default="0", help="Device (0 for GPU, cpu for CPU)")

    # export command
    export_parser = subparsers.add_parser("export", help="Export trained model to ONNX")
    export_parser.add_argument("--scenario", required=True, choices=list(SCENARIO_CONFIGS.keys()),
                               help="Scenario name")
    export_parser.add_argument("--imgsz", type=int, default=640, help="Image size")

    # validate command
    val_parser = subparsers.add_parser("validate", help="Validate trained model")
    val_parser.add_argument("--scenario", required=True, choices=list(SCENARIO_CONFIGS.keys()),
                            help="Scenario name")
    val_parser.add_argument("--source", default=None, help="Path to image/video for validation")
    val_parser.add_argument("--conf", type=float, default=0.25, help="Confidence threshold")

    # all-in-one command
    all_parser = subparsers.add_parser("all", help="Train + Export + Validate in one go")
    all_parser.add_argument("--scenario", required=True, choices=list(SCENARIO_CONFIGS.keys()),
                            help="Scenario name")
    all_parser.add_argument("--data", required=True, help="Path to dataset YAML file")
    all_parser.add_argument("--model-size", default=None, help="Model size override")
    all_parser.add_argument("--epochs", type=int, default=None, help="Number of training epochs")
    all_parser.add_argument("--imgsz", type=int, default=640, help="Image size")
    all_parser.add_argument("--device", default="0", help="Device")
    all_parser.add_argument("--conf", type=float, default=0.25, help="Confidence threshold for validation")

    args = parser.parse_args()

    if args.command is None:
        parser.print_help()
        sys.exit(1)

    if args.command == "train":
        cfg = SCENARIO_CONFIGS[args.scenario]
        epochs = args.epochs or cfg["default_epochs"]
        train(args.scenario, args.data, args.model_size, epochs, args.imgsz, args.device)

    elif args.command == "export":
        export_onnx(args.scenario, args.imgsz)

    elif args.command == "validate":
        validate(args.scenario, args.source, args.conf)

    elif args.command == "all":
        cfg = SCENARIO_CONFIGS[args.scenario]
        epochs = args.epochs or cfg["default_epochs"]
        train(args.scenario, args.data, args.model_size, epochs, args.imgsz, args.device)
        export_onnx(args.scenario, args.imgsz)
        validate(args.scenario, conf=args.conf)


if __name__ == "__main__":
    main()
