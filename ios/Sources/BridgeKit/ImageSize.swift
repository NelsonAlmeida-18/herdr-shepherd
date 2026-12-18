import CoreGraphics

/// Size that fits `maxSide` on the longest side, keeping the aspect ratio. Never enlarges.
public func fittedSize(_ size: CGSize, maxSide: CGFloat = 1600) -> CGSize {
    let longest = max(size.width, size.height)
    guard longest > maxSide else { return size }
    let k = maxSide / longest
    return CGSize(width: (size.width * k).rounded(), height: (size.height * k).rounded())
}
