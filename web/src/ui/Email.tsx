/** An email address, which breaks after the @ if it has to. Other text is shown as it is. */
export function Email({ children: address }: { children: string }) {
  const at = address.lastIndexOf("@") + 1;
  return (
    <>
      {address.slice(0, at)}
      <wbr />
      {address.slice(at)}
    </>
  );
}
