## Rules

| Rule | Why |
|---|---|
| Do not build this tab. Place it with `ui.template` and id `computer` → guide/templates. | Kyeot measures the My Computer tab (network, disk, CPU, memory, battery) itself. It is a sensor template. |
| Do not `data.put` under the names `netwatch`, `disk`, or `system`. | Kyeot's sensors upload those bundles. |
| Do not create monitoring scripts or routines for them. | The sensors already measure and upload. |
