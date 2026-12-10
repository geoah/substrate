// Substrate Apps' own components: what an app over records needs and
// OpenUI's libraries lack. Each is a React component with a schema, added
// to a library beside OpenUI's own, so a program calls it like any other
// and a builder's prompt lists it with the rest.
export { Chips } from "./Chips"
export { Dialog } from "./Dialog"
export { Facts } from "./Facts"
export { Image } from "./Image"
export { Island } from "./Island"
export { Empty, Notice } from "./Notice"
export { Popover } from "./Popover"
export { Progress } from "./Progress"
export { Rating } from "./Rating"
export { RecordItem, Records } from "./Records"
export { AppRuntimeContext, type AppRuntime, type Refusals } from "./shared"
export { Tab, Tabs } from "./Tabs"
export { Tags } from "./Tags"

export { COMPONENTS_VERSION } from "./version"
